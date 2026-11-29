//go:build windows

package main

import (
 "context"
 "errors"
 "os"
 "os/exec"
 "strconv"
 "syscall"
 "time"

 "golang.org/x/sys/windows"
)

// Xray receives a private console in Session 0. The service never attaches
// its own console; a short-lived helper sends Ctrl+C only to that console.
func prepareXrayProcess(cmd *exec.Cmd){
 cmd.SysProcAttr=&syscall.SysProcAttr{CreationFlags:0x00000010} // CREATE_NEW_CONSOLE
}
func signalXrayProcess(pid int)error{
 exe,e:=os.Executable();if e!=nil{return e}
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 cmd:=exec.CommandContext(ctx,exe,"-signal-xray-child="+strconv.Itoa(pid))
 cmd.SysProcAttr=&syscall.SysProcAttr{CreationFlags:0x08000000} // CREATE_NO_WINDOW
 return cmd.Run()
}
func signalXrayConsole(pid int)error{
 if pid<=0{return errors.New("invalid child PID")}
 k:=windows.NewLazySystemDLL("kernel32.dll")
 _,_,_=k.NewProc("FreeConsole").Call()
 ok,_,e:=k.NewProc("AttachConsole").Call(uintptr(pid));if ok==0{return e}
 defer k.NewProc("FreeConsole").Call()
 // The helper ignores Ctrl+C; the dedicated Xray console receives it.
 ok,_,e=k.NewProc("SetConsoleCtrlHandler").Call(0,1);if ok==0{return e}
 ok,_,e=k.NewProc("GenerateConsoleCtrlEvent").Call(0,0);if ok==0{return e}
 time.Sleep(500*time.Millisecond)
 return nil
}
