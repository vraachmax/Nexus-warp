package main
import("encoding/json";"strings";"testing")
func TestAutomaticTunEngine(t *testing.T){
 for _,tc:=range []struct{link,want string}{
 {"vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls","xray"},
 {"vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=xhttp","xray"},
 {"trojan://password@example.com:443?security=tls","xray"},
 {"vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&udp=false","mihomo"},
 {"ss://aes-256-gcm:password@example.com:8388","mihomo"},
 {"hysteria2://password@example.com:443","mihomo"},
 {"socks5://example.com:1080","mihomo"},
 }{
  n,e:=desktopNode(tc.link);if e!=nil{t.Fatal(e)}
  if got:=selectTunEngine(n);got!=tc.want{t.Fatalf("engine = %s; want %s",got,tc.want)}
  _,rows,rejected := catalogNodes([]string{tc.link}, true)
  if rejected.total()!=0||len(rows)!=1||rows[0]["engine"]!=tc.want{t.Fatal("catalog engine mismatch")}
 }
}
func TestXrayRuntimeProbeIsAuthenticated(t *testing.T){
 n,e:=desktopNode("trojan://password@example.com:443?security=tls");if e!=nil{t.Fatal(e)}
 secret:=strings.Repeat("a",64)
 raw,e:=xrayConfig(n,12345,secret,true);if e!=nil{t.Fatal(e)}
 var c map[string]any;if json.Unmarshal(raw,&c)!=nil{t.Fatal("invalid config")}
 in:=c["inbounds"].([]any);if len(in)!=2||len(c["outbounds"].([]any))!=2{t.Fatal("unexpected inbound/outbound")}
 probe:=in[1].(map[string]any)
 if probe["listen"]!="127.0.0.1"||probe["protocol"]!="http"{t.Fatal("probe exposed")}
 a:=probe["settings"].(map[string]any)["accounts"].([]any)[0].(map[string]any)
 if a["pass"]!=secret||a["user"]!="nexus"{t.Fatal("probe not authenticated")}
 if _,e=xrayConfig(n,12345,"",true);e==nil{t.Fatal("empty password accepted")}
}
