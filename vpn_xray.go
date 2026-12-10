package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "net/url"
 "time"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
)

// Injected by the packager from the executable in the pinned official archive.
// A development binary without this value cannot launch even validation.
var xrayCoreHash string
var xrayWintunHash string
var errXrayUnsupported = errors.New("Конфигурация пока не поддерживается адаптером Xray")

func verifiedXrayCore()(string,error){
 if len(xrayCoreHash)!=64||len(xrayWintunHash)!=64{return "",errors.New("Xray/Wintun отсутствуют в проверенной сборке")}
 exe,e:=os.Executable();if e!=nil{return "",e}
 path:=filepath.Join(filepath.Dir(exe),"xray.exe")
 f,e:=os.Open(path);if e!=nil{return "",errors.New("Xray отсутствует; переустановите NEXUS")}
 defer f.Close()
 h:=sha256.New();if _,e=io.Copy(h,f);e!=nil||hex.EncodeToString(h.Sum(nil))!=xrayCoreHash{return "",errors.New("Контрольная сумма Xray не совпадает")}
 dll,e:=os.Open(filepath.Join(filepath.Dir(exe),"wintun.dll"))
 if e!=nil{return "",errors.New("Wintun отсутствует; переустановите NEXUS")}
 defer dll.Close()
 h.Reset();if _,e=io.Copy(h,dll);e!=nil||hex.EncodeToString(h.Sum(nil))!=xrayWintunHash{return "",errors.New("Контрольная сумма Wintun не совпадает")}
 return path,nil
}
func nodeString(n map[string]any,k string)string{v,_:=n[k].(string);return v}

// Convert only the canonical, already filtered NEXUS node. Never run
// a provider's complete configuration, route rules, scripts or listeners.
func xrayOutbound(n map[string]any)(map[string]any,error){
 p:=nodeString(n,"type");host:=nodeString(n,"server");port,ok:=n["port"].(int)
 if !ok||port<1||port>65535||host==""||strings.ContainsAny(host," /\\@?#%\r\n\t"){return nil,errXrayUnsupported}
 if strings.Contains(host,":")&&net.ParseIP(host)==nil{return nil,errXrayUnsupported}
 if n["skip-cert-verify"]==true{return nil,errXrayUnsupported}
 out:=map[string]any{"tag":"nexus-out","protocol":p}
 switch p{
 case "vless":
  id:=nodeString(n,"uuid");if id==""{return nil,errXrayUnsupported}
  user:=map[string]any{"id":id,"encryption":"none"}
  if f:=nodeString(n,"flow");f!=""{if f!="xtls-rprx-vision"{return nil,errXrayUnsupported};user["flow"]=f}
  out["settings"]=map[string]any{"vnext":[]any{map[string]any{"address":host,"port":port,"users":[]any{user}}}}
 case "trojan":
  pass:=nodeString(n,"password");if pass==""{return nil,errXrayUnsupported}
  out["settings"]=map[string]any{"servers":[]any{map[string]any{"address":host,"port":port,"password":pass}}}
 default:return nil,errXrayUnsupported
 }
 if n["tls"]!=true{return nil,errXrayUnsupported}
 network:=nodeString(n,"network")
 if network==""{network="tcp"}
 stream:=map[string]any{"network":network,"security":"tls"}
 sni:=nodeString(n,"servername");if sni==""{sni=nodeString(n,"sni")}
 if sni==""{sni=host}
 tls:=map[string]any{"serverName":sni,"allowInsecure":false}
 if pin:=nodeString(n,"fingerprint");pin!=""{tls["pinnedPeerCertSha256"]=pin}
 if fp:=nodeString(n,"client-fingerprint");fp!=""{tls["fingerprint"]=fp}
 if alpn,ok:=n["alpn"].([]string);ok{tls["alpn"]=alpn}
 if r,ok:=n["reality-opts"].(map[string]string);ok{
  if p!="vless"||r["public-key"]==""{return nil,errXrayUnsupported}
  stream["security"]="reality"
  reality:=map[string]any{"serverName":sni,"publicKey":r["public-key"],"shortId":r["short-id"],"fingerprint":"chrome"}
  if fp:=nodeString(n,"client-fingerprint");fp!=""{reality["fingerprint"]=fp}
  stream["realitySettings"]=reality
 }else{stream["tlsSettings"]=tls}
 switch network{
 case "tcp":
 case "grpc":
  g,ok:=n["grpc-opts"].(map[string]string);if !ok||g["grpc-service-name"]==""{return nil,errXrayUnsupported}
  settings := map[string]any{"serviceName": g["grpc-service-name"]}
  switch g["grpc-mode"] {
  case "":
  case grpcMultiMode:
   if p != "vless" || n["udp"] == false || nodeString(n,"flow") != "" { return nil, errXrayUnsupported }
   // Xray v26.10.31 dial.go selects TunMulti when this flag is set.
   settings["multiMode"] = true
  default: return nil, errXrayUnsupported
  }
  stream["grpcSettings"] = settings
 case "ws":
  w,ok:=n["ws-opts"].(map[string]any);if !ok{return nil,errXrayUnsupported}
  settings:=map[string]any{}
  if path,ok:=w["path"].(string);ok&&path!=""{settings["path"]=path}
  if headers,ok:=w["headers"].(map[string]string);ok{
   if host:=headers["Host"];host!=""{settings["headers"]=map[string]string{"Host":host}}
   if w["v2ray-http-upgrade"]==true{delete(settings,"headers");if host!=""{settings["host"]=host}}
  }
  if w["v2ray-http-upgrade"]==true{stream["network"]="httpupgrade";stream["httpupgradeSettings"]=settings}else{stream["wsSettings"]=settings}
 case "xhttp":
  x,ok:=n["xhttp-opts"].(map[string]any);if !ok||p!="vless"{return nil,errXrayUnsupported}
  settings:=map[string]any{}
  for k,v:=range x{switch k{case "path","host","mode":if _,ok:=v.(string);!ok{return nil,errXrayUnsupported};settings[k]=v;default:return nil,errXrayUnsupported}}
  stream["xhttpSettings"]=settings
 default:return nil,errXrayUnsupported
 }
 out["streamSettings"]=stream
 return out,nil
}

// Select from canonical parameters, not from provider labels or untrusted hints.
// Xray is preferred for the supported VLESS/Trojan subset. Explicit UDP
// disabling cannot currently be represented by this Xray adapter.
func selectTunEngine(n map[string]any)string{
 if usesGRPCMulti(n) { return "xray" }
 if n["udp"]==false{return "mihomo"}
 if _,e:=xrayOutbound(n);e==nil{return "xray"}
 return "mihomo"
}
func xrayTunConfig(n map[string]any)([]byte,error){return xrayConfig(n,0,"",true)}
func xrayConfig(n map[string]any,probePort int,secret string,bypassRU bool)([]byte,error){
 out,e:=xrayOutbound(n);if e!=nil{return nil,e}
 settings:=map[string]any{
  "name":tunDevice,"desc":"NEXUS","mtu":1500,
  "gateway":[]string{"198.18.0.1/30","fdfe:dcba:9876::1/126"},
  "dns":[]string{"1.1.1.1","2606:4700:4700::1111"},
  "autoSystemRoutingTable":[]string{"0.0.0.0/0","::/0"},
  "autoOutboundsInterface":"auto","autoSystemWfpBlockLeak":[]string{"dns","misconfigtun"},
 }
 tun:=map[string]any{"tag":"nexus-tun","protocol":"tun","settings":settings}
 outbounds:=[]any{out}
 var rules []any
 if bypassRU{
  tun["sniffing"]=map[string]any{"enabled":true,"destOverride":[]string{"http","tls","quic"}}
  outbounds=append(outbounds,map[string]any{"tag":"nexus-direct","protocol":"freedom"})
  rules=append(rules,map[string]any{"type":"field","inboundTag":[]string{"nexus-tun"},"domain":[]string{"domain:ru"},"outboundTag":"nexus-direct"})
 }
 in:=[]any{tun}
 tags:=[]string{"nexus-tun"}
 if probePort!=0{
  if probePort<1||probePort>65535||len(secret)!=64{return nil,errXrayUnsupported}
  in=append(in,map[string]any{"tag":"nexus-probe","listen":"127.0.0.1","port":probePort,"protocol":"http","settings":map[string]any{"accounts":[]any{map[string]string{"user":"nexus","pass":secret}}}})
  tags=append(tags,"nexus-probe")
 }
 return json.Marshal(map[string]any{"log":map[string]string{"loglevel":"none"},
  "inbounds":in,"outbounds":outbounds,
  "routing":map[string]any{"rules":append(rules,map[string]any{"type":"field","inboundTag":tags,"outboundTag":"nexus-out"})},
 })
}
func validateXrayTun(ctx context.Context,root string,n map[string]any)error{
 if runtime.GOOS!="windows"{return errors.New("Проверка Xray TUN требует Windows")}
 core,e:=verifiedXrayCore();if e!=nil{return e}
 cfg,e:=xrayTunConfig(n);if e!=nil{return e};defer clear(cfg)
 if os.MkdirAll(root,0700)!=nil{return errors.New("Не удалось подготовить каталог Xray")}
 dir,e:=os.MkdirTemp(root,"xray-check-");if e!=nil{return errors.New("Не удалось подготовить каталог Xray")}
 defer os.RemoveAll(dir)
 path:=filepath.Join(dir,"config.json")
 if os.WriteFile(path,cfg,0600)!=nil{return errors.New("Не удалось записать конфигурацию Xray")}
 cmd:=exec.CommandContext(ctx,core,"run","-test","-config",path)
 cmd.Dir=dir
 if cmd.Run()!=nil{return errors.New("Xray отклонил конфигурацию TUN")}
 return nil
}

// The probe is explicitly routed through the selected VPN outbound.
// It is evidence of proxy HTTPS connectivity, not full Windows route coverage.
func xrayProbeURL(ctx context.Context,s *tunSession,target string)(int,error){
 proxy:=&url.URL{Scheme:"http",Host:s.controller,User:url.UserPassword("nexus",s.secret)}
 tr:=&http.Transport{Proxy:http.ProxyURL(proxy),DisableKeepAlives:true}
 defer tr.CloseIdleConnections()
 client:=&http.Client{Transport:tr,Timeout:8*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 req,e:=http.NewRequestWithContext(ctx,"GET",target,nil);if e!=nil{return 0,e}
 start:=time.Now()
 resp,e:=client.Do(req);if e!=nil{return 0,errors.New("Xray: HTTPS через выбранный узел недоступен")}
 defer resp.Body.Close()
 if resp.StatusCode!=204{return 0,errors.New("Xray: проверка HTTPS не подтверждена")}
 delay:=int(time.Since(start).Milliseconds());if delay<1{delay=1}
 return delay,nil
}
