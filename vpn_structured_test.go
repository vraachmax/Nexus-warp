package main
import("testing";"nexus-connect/internal/vpnhub")
func TestStructuredToEngine(t *testing.T){
 raw:=`{"outbounds":[{"type":"vless","tag":"test","server":"example.com","server_port":443,"uuid":"12345678-1234-1234-1234-123456789abc","tls":{"enabled":true,"server_name":"example.com"},"transport":{"type":"grpc","service_name":"tunnel"}}]}`
 links,skipped,e:=vpnhub.CatalogBodyLinks(raw)
 if e!=nil||skipped!=0{t.Fatal(e)}
 nodes,rows,rejected := catalogNodes(links, true)
 if len(nodes)!=1||len(rows)!=1||rejected.total()!=0{t.Fatal("engine rejected adapter output")}
 n:=nodes[rows[0]["id"]]
 if n["network"]!="grpc"||n["tls"]!=true||n["skip-cert-verify"]!=false{t.Fatal("wrong engine settings")}
}
