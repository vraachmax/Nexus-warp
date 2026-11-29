package main
import ("bytes";"encoding/json";"os";"path/filepath";"strings";"testing")
func TestSavedCatalogLifecycle(t *testing.T){
 root:=t.TempDir()
 // Test persistence semantics independently of Windows DPAPI.
 fakeCrypt:=func(b []byte,decrypt bool)([]byte,error){out:=append([]byte(nil),b...);for i:=range out{out[i]^=0x7f};return out,nil}
 s:=catalogStore{root:catalogOwnerRoot(root,"owner-a"),crypt:fakeCrypt}
 d,e:=s.read();if e!=nil{t.Fatal(e)}
 rows:=[]map[string]string{{"id":"node-a","label":"Germany","protocol":"vless"}}
 secret:="https://example.com/secret-test-token"
 if e=d.upsert(secret,true,rows,1);e!=nil{t.Fatal(e)}
 if e=d.upsert("https://example.net/another-secret",false,rows,0);e!=nil{t.Fatal(e)}
 if e=s.write(d);e!=nil{t.Fatal(e)}
 raw,e:=os.ReadFile(filepath.Join(s.root,"catalog.dpapi"));if e!=nil||bytes.Contains(raw,[]byte(secret)){t.Fatal("plaintext on disk")}
 d,e=s.read();if e!=nil||len(d.Sources)!=2||!d.Sources[0].DeviceID{t.Fatal("restore failed")}
 p:=d.public();if len(p["nodes"].([]map[string]string))!=1{t.Fatal("dedup failed")}
 encoded,_:=json.Marshal(p);if strings.Contains(string(encoded),"secret"){t.Fatal("secret in response")}
 id:=d.Sources[0].ID
 if e=d.upsert(secret,false,rows,0);e!=nil||d.Sources[0].ID!=id||len(d.Sources)!=2{t.Fatal("update changed identity")}
 if !d.remove(id)||d.remove(id){t.Fatal("remove failed")}
 if e=s.write(d);e!=nil{t.Fatal(e)}
 d,e=s.read();if e!=nil||len(d.Sources)!=1{t.Fatal("remove not persisted")}
 other:=catalogStore{root:catalogOwnerRoot(root,"owner-b"),crypt:fakeCrypt}
 o,e:=other.read();if e!=nil||len(o.Sources)!=0{t.Fatal("cross-account catalog leak")}
}
func TestCatalogRequiresPipeIdentity(t *testing.T){
 r:=controllerDispatch(&api{},controllerRequest{Path:"api/vpn-catalog",Method:"POST",Body:[]byte(`{"action":"list"}`)})
 if r.Status!=403{t.Fatalf("unexpected status %d",r.Status)}
}
