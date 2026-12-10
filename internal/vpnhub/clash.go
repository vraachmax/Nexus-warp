package vpnhub

import (
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/url"
 "strconv"
 "strings"

 "gopkg.in/yaml.v3"
)

var ErrClashUnsupported = errors.New("Clash/Mihomo подписка не содержит совместимых узлов или использует неподдерживаемые параметры")

// Only recognize an explicit proxies key; never treat a URL list as YAML.
func clashCandidate(body string)bool{
 t:=strings.TrimSpace(body)
 if strings.HasPrefix(t,"{"){return len(obj(json.RawMessage(t))["proxies"])>0}
 for _,line:=range strings.Split(t,"\n"){
  line=strings.TrimSpace(line)
  if strings.HasPrefix(line,"proxies:")||strings.HasPrefix(line,"\"proxies\":")||strings.HasPrefix(line,"'proxies':"){return true}
 }
 return false
}

// Parse into nodes, not native configuration. No aliases, custom tags,
// duplicate keys or merge expansion; limits apply before any value decoding.
func safeYAML(n *yaml.Node, depth int, budget *int)bool{
 *budget = *budget - 1
 if *budget<0||depth>32||n.Kind==yaml.AliasNode||n.Anchor!=""{return false}
 switch n.Kind{
 case yaml.DocumentNode:
  if len(n.Content)!=1{return false}
 case yaml.MappingNode:
  if n.Tag!="!!map"||len(n.Content)%2!=0{return false}
  seen:=map[string]bool{}
  for i:=0;i<len(n.Content);i+=2{
   k:=n.Content[i]
   if k.Kind!=yaml.ScalarNode||k.Tag!="!!str"||k.Value=="<<"||seen[k.Value]{return false}
   seen[k.Value]=true
  }
 case yaml.SequenceNode:if n.Tag!="!!seq"{return false}
 case yaml.ScalarNode:
  switch n.Tag{case "!!str","!!int","!!float","!!bool","!!null":default:return false}
 default:return false
 }
 for _,c:=range n.Content{if !safeYAML(c,depth+1,budget){return false}}
 return true
}

func clashObject(n *yaml.Node)object{
 var v map[string]any
 if n.Kind!=yaml.MappingNode||n.Decode(&v)!=nil{return nil}
 b,err:=json.Marshal(v);if err!=nil{return nil}
 return obj(b)
}
func clashLink(o object)(string,bool){
 p:=str(o,"type");host:=str(o,"server");port:=portValue(o,"port");label:=str(o,"name")
 if host==""||port<1||port>65535||len(host)>253||strings.ContainsAny(host," /\\@?#%\r\n\t"){return "",false}
 if strings.Contains(host,":")&&net.ParseIP(host)==nil{return "",false}
 switch p{
 case "vless","trojan":
  keys:="name type server port tls skip-cert-verify network servername sni client-fingerprint alpn reality-opts ws-opts grpc-opts xhttp-opts udp"
  secret:=str(o,"password")
  if p=="vless"{keys+=" uuid flow";secret=str(o,"uuid")}else{keys+=" password"}
  if !allowed(o,keys)||!absentOrFalse(o,"skip-cert-verify"){return "",false}
  if p=="vless"&&!flag(o,"tls"){return "",false}
  if p=="trojan"&&len(o["tls"])>0&&!flag(o,"tls"){return "",false}
  q:=url.Values{"security":{"tls"}}
  sni:=str(o,"servername");if s:=str(o,"sni");s!=""{if sni!=""&&s!=sni{return "",false};sni=s}
  set(q,"sni",sni);set(q,"fp",str(o,"client-fingerprint"));set(q,"flow",str(o,"flow"))
  if len(o["udp"])>0{if string(o["udp"])!="true"&&string(o["udp"])!="false"{return "",false};q.Set("udp",string(o["udp"]))}
  if len(o["alpn"])>0{a,ok:=stringsValue(o["alpn"]);if !ok{return "",false};set(q,"alpn",strings.Join(a,","))}
  if len(o["reality-opts"])>0{
   r:=obj(o["reality-opts"]);if !allowed(r,"public-key short-id"){return "",false}
   q.Set("security","reality");set(q,"pbk",str(r,"public-key"));set(q,"sid",str(r,"short-id"))
  }
  transport:=str(o,"network");if transport==""{transport="tcp"};q.Set("type",transport)
  if transport!="xhttp"&&len(o["xhttp-opts"])>0{return "",false}
  switch transport{
  case "tcp":if len(o["ws-opts"])>0||len(o["grpc-opts"])>0{return "",false}
  case "ws":
   if len(o["grpc-opts"])>0{return "",false};w:=obj(o["ws-opts"]);if !allowed(w,"path headers v2ray-http-upgrade"){return "",false};if len(w["v2ray-http-upgrade"])>0{if flag(w,"v2ray-http-upgrade"){q.Set("type","httpupgrade")}else if !absentOrFalse(w,"v2ray-http-upgrade"){return "",false}}
   set(q,"path",str(w,"path"));if len(w["headers"])>0{h,ok:=hostHeader(obj(w["headers"]));if !ok{return "",false};set(q,"host",h)}
  case "grpc":
   if len(o["ws-opts"])>0{return "",false};g:=obj(o["grpc-opts"]);if !allowed(g,"grpc-service-name")||str(g,"grpc-service-name")==""{return "",false};set(q,"serviceName",str(g,"grpc-service-name"))
  case "xhttp":
   if p!="vless"||len(o["ws-opts"])>0||len(o["grpc-opts"])>0{return "",false}
   v:=obj(o["xhttp-opts"]);if !allowed(v,"path host mode"){return "",false}
   switch str(v,"mode"){case "", "auto","stream-one","stream-up","packet-up":default:return "",false}
   set(q,"path",str(v,"path"));set(q,"host",str(v,"host"));set(q,"mode",str(v,"mode"))
  default:return "",false
  }
  return labelLink(p,host,port,secret,label,q)
 case "ss":
  if !allowed(o,"name type server port cipher password")||str(o,"password")==""{return "",false}
  cipher:=str(o,"cipher")
  switch cipher{case "aes-128-gcm","aes-192-gcm","aes-256-gcm","chacha20-ietf-poly1305","2022-blake3-aes-128-gcm","2022-blake3-aes-256-gcm","2022-blake3-chacha20-poly1305":default:return "",false}
  u:=url.URL{Scheme:"ss",User:url.UserPassword(cipher,str(o,"password")),Host:net.JoinHostPort(host,strconv.Itoa(port)),Fragment:label}
  return u.String(),true
 case "hysteria2":
  if !allowed(o,"name type server port password sni skip-cert-verify obfs obfs-password")||!absentOrFalse(o,"skip-cert-verify"){return "",false}
  q:=url.Values{};set(q,"sni",str(o,"sni"));set(q,"obfs",str(o,"obfs"));set(q,"obfs-password",str(o,"obfs-password"))
  if q.Get("obfs")!=""&&(q.Get("obfs")!="salamander"||q.Get("obfs-password")==""){return "",false}
  if q.Get("obfs")==""&&q.Get("obfs-password")!=""{return "",false}
  return labelLink(p,host,port,str(o,"password"),label,q)
 }
 return "",false
}

func ClashLinks(body string)([]string,int,error){
 if len(body)>maxSubscription{return nil,0,ErrSubscription}
 dec:=yaml.NewDecoder(strings.NewReader(body))
 var root,extra yaml.Node
 if dec.Decode(&root)!=nil||dec.Decode(&extra)!=io.EOF{return nil,0,ErrClashUnsupported}
 budget:=40000
 if !safeYAML(&root,0,&budget)||len(root.Content)!=1||root.Content[0].Kind!=yaml.MappingNode{return nil,0,ErrClashUnsupported}
 top:=root.Content[0]
 var entries *yaml.Node
 for i:=0;i<len(top.Content);i+=2{if top.Content[i].Value=="proxies"{entries=top.Content[i+1]}}
 if entries==nil||entries.Kind!=yaml.SequenceNode{return nil,0,ErrClashUnsupported}
 if len(entries.Content)>1000{return nil,0,ErrCatalogRowLimit}
 links:=[]string{};skipped:=0
 for _,entry:=range entries.Content{
  link,ok:=clashLink(clashObject(entry));if !ok{skipped++;continue}
  if _,err:=InspectLink(link);err!=nil{skipped++;continue}
  links=append(links,link)
 }
 if len(links)==0{return nil,skipped,ErrClashUnsupported}
 return links,skipped,nil
}
