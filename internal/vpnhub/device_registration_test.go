package vpnhub

import ("context";"net/http";"testing")

func TestDeviceRegistrationScope(t *testing.T) {
 root:=t.TempDir()
 id:=func(link string)string {
  ctx,e:=WithDeviceRegistration(context.Background(),root,link)
  if e!=nil {t.Fatal(e)}
  req,e:=http.NewRequestWithContext(ctx,"GET",link,nil);if e!=nil{t.Fatal(e)}
  applyDeviceRegistration(req)
  return req.Header.Get("X-HWID")
 }
 a:=id("https://example.com/sub/secret")
 if len(a)!=64 || a!=id("https://example.com/renew") || a==id("https://example.net/sub") {t.Fatal("identity not stable or not scoped")}
 ctx,e:=WithDeviceRegistration(context.Background(),root,"https://example.com/sub")
 if e!=nil{t.Fatal(e)}
 req,_:=http.NewRequestWithContext(ctx,"GET","https://example.net/sub",nil)
 applyDeviceRegistration(req)
 if req.Header.Get("X-HWID")!=""{t.Fatal("cross-origin identifier leak")}
 plain,_:=http.NewRequest("GET","https://example.com/sub",nil)
 applyDeviceRegistration(plain)
 if plain.Header.Get("X-HWID")!=""{t.Fatal("registration without opt-in")}
}
