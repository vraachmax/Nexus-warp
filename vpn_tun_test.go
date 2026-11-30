package main
import("encoding/json";"testing")
func TestTUNConfigPolicy(t *testing.T){
 n:=map[string]any{"name":"Nexus tunnel","type":"vless","server":"example.com","port":443}
 raw,e:=tunConfig(n,"127.0.0.1:12345","secret",true);if e!=nil{t.Fatal(e)}
 var c map[string]any;if json.Unmarshal(raw,&c)!=nil{t.Fatal("invalid config")}
 if c["allow-lan"]!=false||c["external-controller"]!="127.0.0.1:12345"||c["secret"]!="secret"{t.Fatal("unsafe controller")}
 rules:=c["rules"].([]any);if len(rules)!=2||rules[0]!="DOMAIN-SUFFIX,ru,DIRECT"||rules[1]!="MATCH,Nexus tunnel"{t.Fatal("direct fallback")}
 v:=c["tun"].(map[string]any);if v["auto-route"]!=true||v["strict-route"]!=true||v["enable"]!=true||v["device"]!=tunDevice{t.Fatal("missing tun flags")}
}
func TestTUNRequiresScopedService(t *testing.T){
 r:=controllerDispatch(&api{},controllerRequest{Path:"api/vpn-tun",Method:"POST",Body:[]byte(`{"action":"state"}`)})
 if r.Status!=403{t.Fatal("unexpected status",r.Status)}
}
