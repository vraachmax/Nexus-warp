//go:build windows

package main

import (
 "encoding/json"
 "errors"
 "fmt"
 "log"
 "os"
 "runtime"
 "path/filepath"
 "syscall"
 "time"
 "unsafe"
 "golang.org/x/sys/windows"
 "golang.org/x/sys/windows/svc"
 "golang.org/x/sys/windows/svc/mgr"
 "nexus-connect/internal/service"
)

const controllerName="NexusNativeController"
const pipeName=`\\.\pipe\NexusNativeController.v1`
var kernel32=windows.NewLazySystemDLL("kernel32.dll")
var createPipe=kernel32.NewProc("CreateNamedPipeW")
var connectPipe=kernel32.NewProc("ConnectNamedPipe")
var disconnectPipe=kernel32.NewProc("DisconnectNamedPipe")
var impersonatePipe=windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

type controllerHandler struct{}
func (controllerHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool,uint32) {
 changes<-svc.Status{State:svc.StartPending}
 controllerServiceMode=true
 root,err:=os.UserConfigDir()
 if err!=nil{return false,1}
 a,err:=service.New(filepath.Join(root,"nexus-native-service"),nil)
 if err!=nil{return false,2}
 logPath:=filepath.Join(a.Root,"controller.log")
 if info,e:=os.Stat(logPath);e==nil && info.Size()>1<<20 { _=os.Remove(logPath+".old"); _=os.Rename(logPath,logPath+".old") }
 f,e:=os.OpenFile(logPath,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600)
 if e!=nil{return false,5}
 defer f.Close()
 logger:=log.New(f,"",log.LstdFlags|log.LUTC)
 logger.Print("controller starting")
 recoverTun(a.Root)
 if recoveryNotice!=""{logger.Print(recoveryNotice)}
 // Create the first pipe before reporting readiness. An existing pipe is a failure.
 first,err:=newControllerPipe(pipeName,true)
 if err!=nil{logger.Print("IPC initialization failed");return false,3}
 done:=make(chan error,1)
 go func(){done<-serveControllerPipe(&api{service:a},first,logger)}()
 changes<-svc.Status{State:svc.Running,Accepts:svc.AcceptStop|svc.AcceptShutdown}
 for {
  select {
  case <-done: logger.Print("IPC listener stopped unexpectedly");return false,4
  case r:=<-requests:
   switch r.Cmd {
   case svc.Interrogate: changes<-r.CurrentStatus
   case svc.Stop,svc.Shutdown:
    changes<-svc.Status{State:svc.StopPending}
    logger.Print("controller stopping")
    tunMu.Lock();cancelTunReconnectLocked("");if currentTun!=nil{_ = stopTunLocked(currentTun,"")};tunMu.Unlock()
    // Process exit closes the pipe and its job handles, terminating owned gateway processes.
    return false,0
   }
  }
 }
}
func newControllerPipe(path string,first bool)(windows.Handle,error){
 name,_:=windows.UTF16PtrFromString(path)
 sd,err:=windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)")
 if err!=nil{return 0,err}
 sa:=windows.SecurityAttributes{Length:uint32(unsafe.Sizeof(windows.SecurityAttributes{})),SecurityDescriptor:sd}
 mode:=uintptr(3) // PIPE_ACCESS_DUPLEX
 if first {mode|=0x00080000} // FILE_FLAG_FIRST_PIPE_INSTANCE
 h,_,e:=createPipe.Call(uintptr(unsafe.Pointer(name)),mode,8,1,65536,65536,0,uintptr(unsafe.Pointer(&sa))) // PIPE_REJECT_REMOTE_CLIENTS
 if h==uintptr(windows.InvalidHandle){return 0,e}
 return windows.Handle(h),nil
}
// Resolve the actual elevated broker account from the authenticated local pipe.
// Never accept a SID or filesystem path from JSON. Revert before disk/network IO.
func pipeCatalogOwner(h windows.Handle)(string,error){
 runtime.LockOSThread()
 defer runtime.UnlockOSThread()
 ok,_,err:=impersonatePipe.Call(uintptr(h))
 if ok==0{return "",err}
 defer func(){if windows.RevertToSelf()!=nil { os.Exit(6) }}()
 var token windows.Token
 if err:=windows.OpenThreadToken(windows.CurrentThread(),windows.TOKEN_QUERY,true,&token);err!=nil{return "",err}
 defer token.Close()
 user,err:=token.GetTokenUser()
 if err!=nil{return "",err}
 return user.User.Sid.String(),nil
}
func serveControllerPipe(a *api,h windows.Handle,logger *log.Logger) error {
 f:=os.NewFile(uintptr(h),"nexus-controller-pipe")
 if f==nil {windows.CloseHandle(h);return errors.New("pipe unavailable")}
 defer f.Close()
 for {
  if err:=serveControllerPipeRequest(a,h,f,logger);err!=nil{return err}
 }
}

func serveControllerPipeRequest(a *api,h windows.Handle,f *os.File,logger *log.Logger) error {
 result,_,e:=connectPipe.Call(uintptr(h),0)
 if result==0 && e!=syscall.Errno(535) {return e}
 req,err:=readControllerRequest(f)
 response:=controllerError(400,"Неверный запрос IPC")
 if err==nil {
  if req.Path=="api/vpn-catalog" || req.Path=="api/vpn-tun" {owner,e:=pipeCatalogOwner(h);if e!=nil {response=controllerError(403,"Не удалось определить владельца каталога")} else {response=controllerDispatchScoped(a,req,owner)}} else {response=controllerDispatch(a,req)}
 }
 // The response frame is drained before disconnect; keep the first handle
 // alive to prevent name squatting and a gap between consecutive clients.
 if json.NewEncoder(f).Encode(response)==nil { _=windows.FlushFileBuffers(h) }
 if response.Status>=400 {logger.Printf("request completed with status %d",response.Status)}
 result,_,e=disconnectPipe.Call(uintptr(h))
 if result==0 && e!=syscall.Errno(233) {return e} // ERROR_PIPE_NOT_CONNECTED
 return nil
}

func waitService(s *mgr.Service,want svc.State)error{
 for i:=0;i<60;i++{
  state,err:=s.Query();if err!=nil{return err}
  if state.State==want{return nil}
  time.Sleep(500*time.Millisecond)
 }
 return fmt.Errorf("service did not reach state %v",want)
}
func stopController(s *mgr.Service)error{
 status,err:=s.Query();if err!=nil{return err}
 if status.State==svc.Stopped{return nil}
 if status.State!=svc.StopPending{if _,err=s.Control(svc.Stop);err!=nil{return err}}
 return waitService(s,svc.Stopped)
}
func windowsServiceAction(action string)error{
 if action=="run"{return svc.Run(controllerName,controllerHandler{})}
 if action!="install"&&action!="stop"&&action!="remove"{return errors.New("unknown service action")}
 manager,err:=mgr.Connect();if err!=nil{return err};defer manager.Disconnect()
 s,err:=manager.OpenService(controllerName)
 if err!=nil {
  if !errors.Is(err,syscall.Errno(1060)){return err} // ERROR_SERVICE_DOES_NOT_EXIST
  if action!="install"{return nil}
  exe,e:=os.Executable();if e!=nil{return e}
  s,err=manager.CreateService(controllerName,exe,mgr.Config{DisplayName:"NEXUS Native Controller",StartType:mgr.StartAutomatic},"-service-action=run")
  if err!=nil{return err}
 }
 defer s.Close()
 if action=="stop"{return stopController(s)}
 if action=="remove"{if err=stopController(s);err!=nil{return err};return s.Delete()}
 state,err:=s.Query();if err!=nil{return err}
 if state.State==svc.Running{return nil}
 if state.State!=svc.StartPending{if err=s.Start();err!=nil{return err}}
 return waitService(s,svc.Running)
}
