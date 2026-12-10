package main
import("testing";"nexus-connect/internal/vpnhub")
func TestClashEngineMapping(t *testing.T){
 raw:=`proxies:
  - {name: test, type: vless, server: example.com, port: 443, uuid: 12345678-1234-1234-1234-123456789abc, tls: true, udp: true, network: grpc, grpc-opts: {grpc-service-name: vpn}}
`
 lines,skipped,e:=vpnhub.CatalogBodyLinks(raw);if e!=nil||skipped!=0{t.Fatal(e)}
 nodes,rows,rejected := catalogNodes(lines, true);if len(nodes)!=1||len(rows)!=1||rejected.total()!=0{t.Fatal("engine mapping rejected")}
 n:=nodes[rows[0]["id"]];if n["network"]!="grpc"||n["udp"]!=true||n["skip-cert-verify"]!=false{t.Fatal("engine mapping lost fields")}
}
