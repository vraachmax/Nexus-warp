package main
import("encoding/json";"testing")
func TestXrayNativeTunConfiguration(t *testing.T){
 for _,link:=range []string{
 "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=xhttp&path=%2Fvpn&mode=packet-up",
 "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=httpupgrade&path=%2Fvpn",
 "trojan://test-password@example.com:443?security=tls&type=tcp",
 }{
  n,e:=desktopNode(link);if e!=nil{t.Fatal(e)}
  b,e:=xrayTunConfig(n);if e!=nil{t.Fatal(e)}
  var c map[string]any;if json.Unmarshal(b,&c)!=nil{t.Fatal("invalid config")}
  in:=c["inbounds"].([]any);out:=c["outbounds"].([]any)
  if len(in)!=1||len(out)!=2{t.Fatal("unexpected direct fallback or listener")}
  v:=in[0].(map[string]any);if v["protocol"]!="tun"{t.Fatal("not native tun")}
  opts:=v["settings"].(map[string]any);if opts["autoOutboundsInterface"]!="auto"||len(opts["autoSystemRoutingTable"].([]any))!=2{t.Fatal("missing route settings")}
  o:=out[0].(map[string]any);if o["tag"]!="nexus-out"{t.Fatal("wrong outbound")}
  if link==""{t.Fatal("empty fixture")}
 }
}
func TestXrayRejectsInsecureOrUnknown(t *testing.T){
 n,e:=desktopNode("trojan://test-password@example.com:443?security=tls");if e!=nil{t.Fatal(e)}
 n["skip-cert-verify"]=true
 if _,e=xrayTunConfig(n);e==nil{t.Fatal("insecure TLS accepted")}
 n["skip-cert-verify"]=false;n["network"]="unknown"
 if _,e=xrayTunConfig(n);e==nil{t.Fatal("unknown transport accepted")}
}

func TestTLSPeerPin(t *testing.T) {
 const pin="bbbbaaaa1111222233334444555566667777888899990000aaaabbbbccccdddd"
 const link="trojan://fixture@192.0.2.1:443?security=tls"
 n,err:=desktopNode(link+"&pcs="+pin)
 if err!=nil || n["fingerprint"]!=pin{t.Fatal("Mihomo certificate pin missing",err)}
 outbound,err:=xrayOutbound(n)
 if err!=nil{t.Fatal(err)}
 tls:=outbound["streamSettings"].(map[string]any)["tlsSettings"].(map[string]any)
 if tls["pinnedPeerCertSha256"]!=pin || tls["allowInsecure"]!=false{t.Fatal("Xray certificate pin missing")}
 for _,invalid:=range []string{"","0011","%zz",pin+"&pcs="+pin}{
  if _,err:=desktopNode(link+"&pcs="+invalid);err==nil{t.Fatal("Invalid pin accepted")}
 }
}
