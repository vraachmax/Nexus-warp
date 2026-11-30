package main
import("path/filepath";"strings";"testing")
func TestTunJournalPaths(t *testing.T){
 root:=t.TempDir()
 valid:=filepath.Join("vpn-catalogs",strings.Repeat("a",64),"tun-123")
 if !validTunRuntime(valid){t.Fatal("valid path rejected")}
 for _,p:=range []string{"../escape",filepath.Join("vpn-catalogs",strings.Repeat("a",64),"tun-123","..","other"),filepath.Join("vpn-catalogs",strings.Repeat("z",64),"tun-123"),"C:/Windows"}{if validTunRuntime(p){t.Fatal("unsafe path accepted")}}
 if e:=saveTunJournal(root,filepath.Join(root,valid),"owner","xray",strings.Repeat("b",64));e!=nil{t.Fatal(e)}
 j,e:=readTunJournal(root);if e!=nil||j.RuntimeDir!=valid||j.Engine!="xray"||j.PhysicalDNS!=strings.Repeat("b",64){t.Fatal("bad journal",e)}
 if e=clearTunJournal(root);e!=nil{t.Fatal(e)}
}
