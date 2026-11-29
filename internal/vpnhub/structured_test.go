package vpnhub
import("encoding/base64";"net/url";"strings";"testing")
const xrayFixture = `{"remarks":"Frankfurt","inbounds":[{"protocol":"socks"}],"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"example.com","port":443,"users":[{"id":"12345678-1234-1234-1234-123456789abc","encryption":"none","flow":"xtls-rprx-vision"}]}]},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"test-public-key","shortId":"abcd","fingerprint":"chrome"}}},{"protocol":"freedom"}]}`
const singFixture = `{"outbounds":[{"type":"trojan","tag":"NL","server":"example.net","server_port":443,"password":"example-password","tls":{"enabled":true,"server_name":"example.net"},"transport":{"type":"ws","path":"/vpn","headers":{"Host":"example.net"}}},{"type":"direct"}]}`
func TestStructuredCatalog(t *testing.T){
 for _,tc:=range []struct{raw,proto,security,transport string}{{xrayFixture,"vless","reality","tcp"},{singFixture,"trojan","tls","ws"}}{
  for _,body:=range []string{tc.raw,base64.StdEncoding.EncodeToString([]byte(tc.raw))}{
   lines,skipped,err:=CatalogBodyLinks(body);if err!=nil||len(lines)!=1||skipped!=1{t.Fatalf("unexpected result %d %d %v",len(lines),skipped,err)}
   u,e:=url.Parse(lines[0]);if e!=nil||u.Scheme!=tc.proto||u.Query().Get("security")!=tc.security||u.Query().Get("type")!=tc.transport{t.Fatal("wrong mapping")}
   p,e:=InspectSubscriptionBody(body);if e!=nil||p.Protocols[tc.proto]!=1||p.Skipped!=1{t.Fatal("wrong preview")}
  }
 }
}
func TestStructuredRejectsUnsupportedAndInsecure(t *testing.T){
 for _,body:=range []string{
  strings.Replace(singFixture,`"enabled":true`,`"enabled":true,"insecure":true`,1),
  strings.Replace(singFixture,`"type":"ws"`,`"type":"xhttp"`,1),
  strings.Replace(singFixture,`"server_port":443`,`"server_port":443,"detour":"direct"`,1),
  strings.Replace(xrayFixture,`"encryption":"none"`,`"encryption":"custom"`,1),
  strings.Replace(xrayFixture,`"protocol":"vless"`,`"protocol":"vless","proxySettings":{"tag":"direct"}`,1),
 }{
  if _,_,e:=CatalogBodyLinks(body);e==nil||strings.Contains(e.Error(),"example-password"){t.Fatal("accepted unsafe/unsupported input or exposed credential")}
 }
}
