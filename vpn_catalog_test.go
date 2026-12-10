package main

import (
 "context"
 "encoding/json"
 "strings"
 "testing"
)

func TestCatalogCanonicalIDAndRedactedOutput(t *testing.T) {
 const link = "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&sni=example.com#Germany"
 nodes, rows, skipped , _:= catalogNodes([]string{link, link, "bogus://bad", "vless://id@example.com:443?security=none"})
 if len(nodes)!=1 || len(rows)!=1 || skipped!=2 {t.Fatalf("unexpected catalog counts: %d %d %d",len(nodes),len(rows),skipped)}
 if rows[0]["protocol"]!="vless" || rows[0]["label"]!="Germany · example.com:443" || len(rows[0]["id"])!=64 {t.Fatal("incorrect display metadata")}
 data,_:=json.Marshal(rows)
 if strings.Contains(string(data),"12345678") || strings.Contains(string(data),"vless://") {t.Fatal("credentials returned")}
 _, again, _, _:=catalogNodes([]string{link})
 if again[0]["id"]!=rows[0]["id"] {t.Fatal("unstable ID")}
}

func TestCatalogDirectImportNoVM(t *testing.T) {
 const link="vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls#test"
 normalized,nodes,rows,skipped,err:=loadNodeCatalog(context.Background(),t.TempDir(),link,false)
 if err!=nil || normalized!=link || len(nodes)!=1 || len(rows)!=1 || skipped!=0 {t.Fatalf("direct import failed: %v",err)}
}

func TestCatalogRejectsUnapprovedOrEmptyImport(t *testing.T) {
 for _, body:=range []string{`{"action":"import","link":"https://example.com/sub","consent":false}`,`{"action":"import","link":"","consent":true}`,`{"action":"connect","consent":true}`} {
  result:=controllerDispatch(&api{},controllerRequest{Path:"api/vpn-catalog",Method:"POST",Body:[]byte(body)})
  if result.Status!=400 {t.Fatalf("expected rejection, got %d",result.Status)}
 }
}
