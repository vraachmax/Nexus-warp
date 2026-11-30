package main
import("path/filepath";"strings";"testing")
func TestTunJournalPaths(t *testing.T){
 root:=t.TempDir()
 valid:=filepath.Join("vpn-catalogs",strings.Repeat("a",64),"tun-123")
 if !validTunRuntime(valid){t.Fatal("valid path rejected")}
 for _,p:=range []string{"../escape",filepath.Join("vpn-catalogs",strings.Repeat("a",64),"tun-123","..","other"),filepath.Join("vpn-catalogs",strings.Repeat("z",64),"tun-123"),"C:/Windows"}{if validTunRuntime(p){t.Fatal("unsafe path accepted")}}
 if e:=saveTunJournal(root,filepath.Join(root,valid),"owner","xray",strings.Repeat("b",64),false);e!=nil{t.Fatal(e)}
 j,e:=readTunJournal(root);if e!=nil||j.RuntimeDir!=valid||j.Engine!="xray"||j.PhysicalDNS!=strings.Repeat("b",64){t.Fatal("bad journal",e)}
 if e=clearTunJournal(root);e!=nil{t.Fatal(e)}
}

func TestGuardRecoveryNeedsOwner(t *testing.T) {
 root:=t.TempDir()
 dir:=filepath.Join(root,"vpn-catalogs",strings.Repeat("a",64),"tun-42")
 if err:=saveTunJournal(root,dir,"owner","xray",strings.Repeat("b",64),true);err!=nil{t.Fatal(err)}
 oldRoot,pending,notice:=recoveryRoot,recoveryPending,recoveryNotice
 defer func(){recoveryRoot,recoveryPending,recoveryNotice=oldRoot,pending,notice}()
 for _,requester:=range []string{"","another-owner"}{
  recoverTunFor(root,requester)
  j,err:=readTunJournal(root)
  if !recoveryPending||err!=nil||!j.Guard{t.Fatal("Protected recovery intent lost",err)}
 }
}
