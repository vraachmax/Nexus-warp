package vpnhub

import (
 "context"
 "encoding/json"
 "errors"
 "net"
 "net/url"
 "strconv"
 "strings"
)

var ErrStructuredUnsupported = errors.New("JSON подписка не содержит совместимых VLESS/Trojan узлов. Проверьте транспорт, TLS и параметры провайдера.")

type object map[string]json.RawMessage
func obj(raw json.RawMessage) object {var o object; if json.Unmarshal(raw,&o)!=nil{return nil};return o}
func list(raw json.RawMessage) []json.RawMessage {var a []json.RawMessage;if json.Unmarshal(raw,&a)!=nil{return nil};return a}
func str(o object,k string) string {var s string;_ = json.Unmarshal(o[k],&s);return s}
func flag(o object,k string)bool{var b bool;_ = json.Unmarshal(o[k],&b);return b}
func allowed(o object,keys string)bool{
 if o==nil{return false}
 for k:=range o{if !strings.Contains(" "+keys+" "," "+k+" "){return false}}
 return true
}
func absentOrFalse(o object,k string)bool{return len(o[k])==0||string(o[k])=="false"}
func stringsValue(raw json.RawMessage)([]string,bool){var a []string;if json.Unmarshal(raw,&a)!=nil{return nil,false};return a,true}
func set(q url.Values,k,v string){if v!=""{q.Set(k,v)}}
func hostHeader(o object)(string,bool){
 if o==nil{return "",false}
 for k:=range o {if !strings.EqualFold(k,"host"){return "",false}}
 for k:=range o{v:=str(o,k);return v,v!=""}
 return "",true
}
func labelLink(proto,host string,port int,secret,label string,q url.Values)(string,bool){
 if secret==""||len(secret)>2048||host==""||len(host)>253||strings.ContainsAny(host," /\\@?#%\r\n\t")||port<1||port>65535{return "",false}
 if strings.Contains(host,":")&&net.ParseIP(host)==nil{return "",false}
 if proto=="vless" { // Existing Mihomo importer supports the standard UUID credential form.
  if len(secret)!=36{return "",false}
  for i,c:=range secret{if i==8||i==13||i==18||i==23{if c!='-'{return "",false}}else if !strings.ContainsRune("0123456789abcdefABCDEF",c){return "",false}}
 }
 if flow:=q.Get("flow");flow!=""&&flow!="xtls-rprx-vision"{return "",false}
 if q.Get("security")=="reality"&&(proto!="vless"||q.Get("pbk")==""||q.Get("sni")==""){return "",false}
 u:=url.URL{Scheme:proto,User:url.User(secret),Host:net.JoinHostPort(host,strconv.Itoa(port)),RawQuery:q.Encode(),Fragment:label}
 result:=u.String()
 if _,err:=InspectLink(result);err!=nil{return "",false}
 return result,true
}
func portValue(o object,k string)int{var p int;if json.Unmarshal(o[k],&p)!=nil{return 0};return p}

func xrayLink(o object,label string)(string,bool){
 if !allowed(o,"protocol tag settings streamSettings mux"){return "",false}
 p:=str(o,"protocol");if p!="vless"&&p!="trojan"{return "",false}
 if m:=o["mux"];len(m)>0 {v:=obj(m);if !allowed(v,"enabled")||!absentOrFalse(v,"enabled"){return "",false}}
 settings:=obj(o["settings"]);stream:=obj(o["streamSettings"])
 if !allowed(stream,"network security tlsSettings realitySettings tcpSettings rawSettings wsSettings grpcSettings xhttpSettings splithttpSettings httpupgradeSettings"){return "",false}
 q:=url.Values{}
 transport:=str(stream,"network");if transport==""||transport=="raw"{transport="tcp"}
 if transport=="splithttp"{transport="xhttp"}
 for _,k:=range []string{"xhttpSettings","splithttpSettings","httpupgradeSettings"}{
  if len(stream[k])>0 && !((transport=="xhttp"&&(k=="xhttpSettings"||k=="splithttpSettings"))||(transport=="httpupgrade"&&k=="httpupgradeSettings")){return "",false}
 }
 q.Set("type",transport)
 security:=str(stream,"security");if security!="tls"&&security!="reality"{return "",false};q.Set("security",security)
 if security=="tls"{
  if len(stream["realitySettings"])>0{return "",false}
  if raw:=stream["tlsSettings"];len(raw)>0{
   t:=obj(raw);if !allowed(t,"serverName allowInsecure fingerprint alpn")||!absentOrFalse(t,"allowInsecure"){return "",false}
   set(q,"sni",str(t,"serverName"));set(q,"fp",str(t,"fingerprint"))
   if len(t["alpn"])>0{a,ok:=stringsValue(t["alpn"]);if !ok{return "",false};set(q,"alpn",strings.Join(a,","))}
  }
 }else{
  if len(stream["tlsSettings"])>0{return "",false}
  t:=obj(stream["realitySettings"]);if !allowed(t,"serverName fingerprint publicKey password shortId show")||!absentOrFalse(t,"show"){return "",false}
  key:=str(t,"publicKey");if alt:=str(t,"password");alt!=""{if key!=""&&key!=alt{return "",false};key=alt}
  set(q,"pbk",key);set(q,"sid",str(t,"shortId"));set(q,"fp",str(t,"fingerprint"));set(q,"sni",str(t,"serverName"))
 }
 switch transport{
 case "tcp":
  if len(stream["wsSettings"])>0||len(stream["grpcSettings"])>0{return "",false}
  for _,k:=range []string{"tcpSettings","rawSettings"}{if len(stream[k])>0{v:=obj(stream[k]);if !allowed(v,"header"){return "",false};if len(v["header"])>0{h:=obj(v["header"]);if !allowed(h,"type")||str(h,"type")!="none"{return "",false}}}}
 case "ws":
  if len(stream["tcpSettings"])>0||len(stream["rawSettings"])>0||len(stream["grpcSettings"])>0{return "",false}
  w:=obj(stream["wsSettings"]);if !allowed(w,"path headers"){return "",false};set(q,"path",str(w,"path"))
  if len(w["headers"])>0{h,ok:=hostHeader(obj(w["headers"]));if !ok{return "",false};set(q,"host",h)}
 case "grpc":
  if len(stream["tcpSettings"])>0||len(stream["rawSettings"])>0||len(stream["wsSettings"])>0{return "",false}
  g:=obj(stream["grpcSettings"]);if !allowed(g,"serviceName multiMode")||!absentOrFalse(g,"multiMode")||str(g,"serviceName")==""{return "",false};set(q,"serviceName",str(g,"serviceName"))
 case "xhttp","httpupgrade":
  if len(stream["tcpSettings"])>0||len(stream["rawSettings"])>0||len(stream["wsSettings"])>0||len(stream["grpcSettings"])>0{return "",false}
  if transport=="xhttp"{
   if p!="vless"||len(stream["xhttpSettings"])>0&&len(stream["splithttpSettings"])>0{return "",false}
   raw:=stream["xhttpSettings"];if len(raw)==0{raw=stream["splithttpSettings"]}
   v:=obj(raw);if !allowed(v,"path host mode"){return "",false}
   switch str(v,"mode"){case "", "auto","stream-one","stream-up","packet-up":default:return "",false}
   set(q,"mode",str(v,"mode"));set(q,"path",str(v,"path"));set(q,"host",str(v,"host"))
  }else{
   v:=obj(stream["httpupgradeSettings"]);if !allowed(v,"path host"){return "",false}
   set(q,"path",str(v,"path"));set(q,"host",str(v,"host"))
  }
 default:return "",false
 }
 var host,secret string;var port int
 if p=="vless"{
  if !allowed(settings,"vnext"){return "",false}
  servers:=list(settings["vnext"]);if len(servers)!=1{return "",false}
  s:=obj(servers[0]);if !allowed(s,"address port users"){return "",false}
  users:=list(s["users"]);if len(users)!=1{return "",false}
  u:=obj(users[0]);if !allowed(u,"id encryption flow level email")||str(u,"encryption")!="none"{return "",false}
  host,port,secret=str(s,"address"),portValue(s,"port"),str(u,"id");set(q,"flow",str(u,"flow"))
 }else{
  if !allowed(settings,"servers"){return "",false};servers:=list(settings["servers"]);if len(servers)!=1{return "",false}
  s:=obj(servers[0]);if !allowed(s,"address port password level email"){return "",false};host,port,secret=str(s,"address"),portValue(s,"port"),str(s,"password")
 }
 if label==""{label=str(o,"tag")}
 return labelLink(p,host,port,secret,label,q)
}

func singLink(o object,label string)(string,bool){
 p:=str(o,"type");if p!="vless"&&p!="trojan"{return "",false}
 keys:="type tag server server_port tls transport"
 secret:=str(o,"password")
 if p=="vless"{keys+=" uuid flow";secret=str(o,"uuid")}else{keys+=" password"}
 if !allowed(o,keys){return "",false}
 q:=url.Values{"security":{"tls"},"type":{"tcp"}}
 set(q,"flow",str(o,"flow"))
 t:=obj(o["tls"])
 if !allowed(t,"enabled server_name insecure alpn utls reality")||!flag(t,"enabled")||!absentOrFalse(t,"insecure"){return "",false}
 set(q,"sni",str(t,"server_name"))
 if len(t["alpn"])>0{a,ok:=stringsValue(t["alpn"]);if !ok{return "",false};set(q,"alpn",strings.Join(a,","))}
 if len(t["utls"])>0{u:=obj(t["utls"]);if !allowed(u,"enabled fingerprint"){return "",false};if flag(u,"enabled"){if str(u,"fingerprint")==""{return "",false};set(q,"fp",str(u,"fingerprint"))}}
 if len(t["reality"])>0{r:=obj(t["reality"]);if !allowed(r,"enabled public_key short_id"){return "",false};if flag(r,"enabled"){q.Set("security","reality");set(q,"pbk",str(r,"public_key"));set(q,"sid",str(r,"short_id"))}}
 if len(o["transport"])>0{
  tr:=obj(o["transport"]);switch str(tr,"type"){
  case "ws":if !allowed(tr,"type path headers"){return "",false};q.Set("type","ws");set(q,"path",str(tr,"path"));if len(tr["headers"])>0{h,ok:=hostHeader(obj(tr["headers"]));if !ok{return "",false};set(q,"host",h)}
  case "grpc":if !allowed(tr,"type service_name")||str(tr,"service_name")==""{return "",false};q.Set("type","grpc");set(q,"serviceName",str(tr,"service_name"))
  case "httpupgrade":if !allowed(tr,"type path host"){return "",false};q.Set("type","httpupgrade");set(q,"path",str(tr,"path"));set(q,"host",str(tr,"host"))
  default:return "",false
  }
 }
 if label==""{label=str(o,"tag")}
 return labelLink(p,str(o,"server"),portValue(o,"server_port"),secret,label,q)
}

// StructuredLinks extracts individual compatible outbounds, never executes the
// provider config. Unsupported fields reject that outbound instead of silently
// dropping transport or security parameters. The existing engine owns routing.
func StructuredLinks(body string)([]string,int,error){
 if len(body)>maxSubscription{return nil,0,ErrSubscription}
 body=strings.TrimSpace(body)
 var roots []json.RawMessage
 if strings.HasPrefix(body,"["){if json.Unmarshal([]byte(body),&roots)!=nil{return nil,0,ErrSubscription}}else{roots=[]json.RawMessage{json.RawMessage(body)}}
 if len(roots)>1000{return nil,0,ErrSubscription}
 out:=[]string{};skipped,total:=0,0
 for _,raw:=range roots{
  root:=obj(raw);if root==nil{return nil,0,ErrSubscription}
  entries:=list(root["outbounds"])
  if len(entries)==0{skipped++;continue}
  for _,entry:=range entries{
   total++;if total>1000{return nil,0,ErrSubscription}
   o:=obj(entry);if o==nil{skipped++;continue}
   var link string;var ok bool
   if len(o["protocol"])>0 && len(o["type"])==0{link,ok=xrayLink(o,str(root,"remarks"))}else if len(o["type"])>0&&len(o["protocol"])==0{link,ok=singLink(o,"")}
   if !ok{skipped++;continue};out=append(out,link)
  }
 }
 if len(out)==0{return nil,skipped,ErrStructuredUnsupported}
 return out,skipped,nil
}

// CatalogSubscriptionNodes keeps the legacy inspector stable, while exposing
// supported JSON adapters to the actual catalog and accounting for skipped rows.
func CatalogSubscriptionNodes(ctx context.Context,link string)([]string,int,error){
 body, err := fetchSubscription(ctx, link)
 if err != nil { return nil, 0, &CatalogSubscriptionError{Phase: "fetch", Err: err} }
 lines, skipped, err := CatalogBodyLinks(body)
 if err != nil { return nil, skipped, &CatalogSubscriptionError{Phase: "content", Err: err} }
 return lines, skipped, nil
}
// CatalogSubscriptionError identifies the failed phase without exposing response data.
type CatalogSubscriptionError struct {
 Phase string
 Err error
}

func (e *CatalogSubscriptionError) Error() string { return e.Err.Error() }
func (e *CatalogSubscriptionError) Unwrap() error { return e.Err }

func CatalogBodyLinks(body string)([]string,int,error){
 decoded,err:=decodeSubscriptionBody(body);if err!=nil{return nil,0,err}
 if clashCandidate(decoded){return ClashLinks(decoded)}
 if strings.HasPrefix(decoded,"{")||strings.HasPrefix(decoded,"["){return StructuredLinks(decoded)}
 return parseLineSubscription(decoded)
}
