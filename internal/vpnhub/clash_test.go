package vpnhub

import("encoding/base64";"net/url";"strings";"testing")

const clashFixture = `mixed-port: 7890
proxies:
  - {name: Frankfurt, type: vless, server: example.com, port: 443, uuid: 12345678-1234-1234-1234-123456789abc, tls: true, udp: true, network: ws, ws-opts: {path: /vpn, headers: {Host: example.com}}}
  - name: Netherlands
    type: trojan
    server: example.net
    port: 443
    password: "test-password"
    sni: example.net
  - {name: SS, type: ss, server: example.org, port: 8388, cipher: aes-256-gcm, password: "test-password"}
  - {name: HY2, type: hysteria2, server: example.org, port: 443, password: "test-password"}
  - {name: unsupported, type: direct}
proxy-groups:
  - {name: AUTO, type: select, proxies: [DIRECT, Frankfurt]}
rules:
  - MATCH,DIRECT
`

func TestClashCatalog(t *testing.T){
 for _,body:=range []string{clashFixture,base64.StdEncoding.EncodeToString([]byte(clashFixture))}{
  links,skip,e:=CatalogBodyLinks(body);if e!=nil||len(links)!=4||skip!=1{t.Fatalf("unexpected count %d %d %v",len(links),skip,e)}
  u,_:=url.Parse(links[0]);if u.Query().Get("udp")!="true"||u.Query().Get("type")!="ws"||u.Query().Get("path")!="/vpn"{t.Fatal("transport lost")}
  p,e:=InspectSubscriptionBody(body);if e!=nil||p.Format!="clash-yaml"||p.Protocols["vless"]!=1||p.Skipped!=1{t.Fatal("preview mismatch")}
 }
}
func TestClashRejectsAmbiguousOrUnsafe(t *testing.T){
 for _,body:=range []string{
  "proxies: &a [*a]",
  "proxies: []\nproxies: []",
  "proxies: []\n---\nproxies: []",
  "proxies: [{type: trojan, server: example.com, port: 443, password: secret, skip-cert-verify: true}]",
  "proxies: [{type: trojan, server: example.com, port: 443, password: secret, dialer-proxy: DIRECT}]",
  "proxies: [{type: trojan, server: example.com, port: 443, password: secret, network: xhttp}]",
 }{if _,_,err:=CatalogBodyLinks(body);err==nil||strings.Contains(err.Error(),"secret"){t.Fatal("accepted unsupported or leaked secret")}}
}
