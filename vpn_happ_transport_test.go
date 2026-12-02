package main
import("testing";"nexus-connect/internal/vpnhub")
const xhttpTestLink="vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=xhttp&host=example.com&path=%2Fvpn&mode=packet-up"
func TestHappTransportMapping(t *testing.T){
 for _,link:=range []string{xhttpTestLink,"vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=splithttp&mode=stream-up"}{
  n,e:=desktopNode(link);if e!=nil||n["network"]!="xhttp"{t.Fatalf("XHTTP mapping: %v",e)}
  if _,ok:=n["xhttp-opts"];!ok{t.Fatal("missing transport settings")}
 }
 n,e:=desktopNode("vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=httpupgrade&path=%2Fvpn")
 if e!=nil||n["network"]!="ws"||n["ws-opts"].(map[string]any)["v2ray-http-upgrade"]!=true{t.Fatal("HTTPUpgrade mapping")}
 for _,suffix:=range []string{"&extra=%7B%7D","&encryption=custom","&mode=unknown","&mode=auto"}{if _,e:=desktopNode(xhttpTestLink+suffix);e==nil{t.Fatal("unsupported or duplicate parameter accepted")}}
}
func TestHappStructuredTransport(t *testing.T){
 for _,body:=range []string{
 `{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"example.com","port":443,"users":[{"id":"12345678-1234-1234-1234-123456789abc","encryption":"none"}]}]},"streamSettings":{"network":"xhttp","security":"tls","xhttpSettings":{"path":"/vpn","host":"example.com","mode":"packet-up"}}}]}`,
 `proxies:
  - {name: test, type: vless, server: example.com, port: 443, uuid: 12345678-1234-1234-1234-123456789abc, tls: true, network: xhttp, xhttp-opts: {path: /vpn, host: example.com, mode: packet-up}}`,
 }{
  links,skip,e:=vpnhub.CatalogBodyLinks(body);if e!=nil||skip!=0||len(links)!=1{t.Fatalf("import: %v",e)}
  n,e:=desktopNode(links[0]);if e!=nil||n["network"]!="xhttp"{t.Fatal("engine mapping failed")}
  if n["xhttp-opts"].(map[string]any)["mode"]!="packet-up"{t.Fatal("mode lost")}
 }
}
