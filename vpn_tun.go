package main

import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
 "sync"
 "time"
)

const tunDevice = "NexusVPN"
const coreHash = "5a0231811a80b27477ebdee15684b41946d01afbd2114534e9a4b256125ca147"
var tunMu sync.Mutex
var currentTun *tunSession
var tunNotice string

type tunSession struct {
 owner,id,label,dir,controller,secret,engine string
 cmd *exec.Cmd
 done chan struct{}
 started time.Time
 delay int
 routes routeSamples
 routeChecked time.Time
 guarded bool
 reconnect *guardedReconnect
 guardInterrupted bool
 routeHealthy bool
}

// All routes and DNS policy are generated here. Provider objects cannot
// supply listeners or routes. This is ordinary VPN, not a verified kill switch.
func tunConfig(node map[string]any,controller,secret string,bypassRU bool) ([]byte,error){
 if usesGRPCMulti(node) {return nil,errUnsupportedCatalogTransport}
 if node["name"]!="Nexus tunnel" || controller=="" || secret==""{return nil,errors.New("invalid tunnel configuration")}
 rules:=[]string{"MATCH,Nexus tunnel"}
 if bypassRU{rules=append([]string{"DOMAIN-SUFFIX,ru,DIRECT"},rules...)}
 config:=map[string]any{
 "mode":"rule","log-level":"silent","allow-lan":false,"ipv6":true,
 "external-controller":controller,"secret":secret,
 "tun":map[string]any{"enable":true,"device":tunDevice,"stack":"mixed","auto-route":true,"strict-route":true,"auto-detect-interface":true,"dns-hijack":[]string{"any:53","tcp://any:53"},"inet6-address":[]string{"fdfe:dcba:9876::1/126"}},
 "dns":map[string]any{"enable":true,"ipv6":true,"enhanced-mode":"fake-ip","fake-ip-range":"198.18.0.1/16","default-nameserver":[]string{"1.1.1.1"},"proxy-server-nameserver":[]string{"https://1.1.1.1/dns-query"},"nameserver":[]string{"https://1.1.1.1/dns-query#Nexus tunnel"}},
 "proxies":[]any{node},"rules":rules,
 }
 if bypassRU {
  config["sniffer"]=map[string]any{
   "enable":true,"parse-pure-ip":true,"override-destination":true,
   "sniff":map[string]any{"HTTP":map[string]any{"ports":[]string{"1-65535"}},"TLS":map[string]any{"ports":[]string{"1-65535"}},"QUIC":map[string]any{"ports":[]int{443}}},
  }
 }
 return json.Marshal(config)
}
func verifiedTunCore()(string,error){
 exe,e:=os.Executable();if e!=nil{return "",e}
 core:=filepath.Join(filepath.Dir(exe),"mihomo.exe")
 f,e:=os.Open(core);if e!=nil{return "",errors.New("Сетевой движок отсутствует; переустановите NEXUS")}
 defer f.Close()
 h:=sha256.New();if _,e=io.Copy(h,f);e!=nil||hex.EncodeToString(h.Sum(nil))!=coreHash{return "",errors.New("Контрольная сумма сетевого движка не совпадает")}
 return core,nil
}
func tunAdapterUp()bool{
 ifs,e:=net.Interfaces();if e!=nil{return false}
 for _,i:=range ifs{if strings.EqualFold(i.Name,tunDevice)&&i.Flags&net.FlagUp!=0{return true}}
 return false
}
func tunOccupied()bool{
 tunMu.Lock();defer tunMu.Unlock()
 return currentTun!=nil||tunAdapterUp()||recoveryPending
}
func tunRequest(ctx context.Context,s *tunSession,method,path string,body []byte)([]byte,error){
 tr:=&http.Transport{Proxy:nil,DisableKeepAlives:true}
 defer tr.CloseIdleConnections()
 client:=&http.Client{Transport:tr,Timeout:10*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 req,e:=http.NewRequestWithContext(ctx,method,"http://"+s.controller+path,bytes.NewReader(body));if e!=nil{return nil,e}
 req.Header.Set("Authorization","Bearer "+s.secret);req.Header.Set("Content-Type","application/json")
 resp,e:=client.Do(req);if e!=nil{return nil,errors.New("Локальный контроллер TUN недоступен")}
 defer resp.Body.Close()
 if resp.StatusCode<200||resp.StatusCode>=300{return nil,errors.New("Локальный контроллер TUN отклонил запрос")}
 return io.ReadAll(io.LimitReader(resp.Body,65536))
}
func tunProbe(ctx context.Context,s *tunSession)(int,error){
 return probeTunURL(ctx,s,"https://www.gstatic.com/generate_204")
}
func probeTunURL(ctx context.Context,s *tunSession,target string)(int,error){
 if s.engine=="xray"{return xrayProbeURL(ctx,s,target)}
 q:=url.Values{"url":{target},"timeout":{"5000"}}
 data,e:=tunRequest(ctx,s,"GET","/proxies/Nexus%20tunnel/delay?"+q.Encode(),nil)
 if e!=nil{return 0,e}
 var d struct{Delay int}
 if json.Unmarshal(data,&d)!=nil||d.Delay<=0||d.Delay>10000{return 0,errors.New("Выбранный сервер не прошёл проверку HTTPS")}
 return d.Delay,nil
}
func waitTunDown()bool{
 for i:=0;i<40;i++{if !tunAdapterUp(){return true};time.Sleep(100*time.Millisecond)}
 return !tunAdapterUp()
}
// Caller owns tunMu. API disables TUN before stopping process so engine has
// a chance to undo routes/DNS. Force termination is a bounded fallback.
func stopTunLocked(s *tunSession,disconnectOwner string)error{
 s.reconnect=nil
 graceful:=false
 if s.engine=="xray"{
  select{case <-s.done:graceful=true;default:
   if signalXrayProcess(s.cmd.Process.Pid)==nil{
    select{case <-s.done:graceful=true;case <-time.After(12*time.Second):}
   }
  }
 }else{
  ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
  _,e:=tunRequest(ctx,s,"PATCH","/configs",[]byte(`{"tun":{"enable":false}}`))
  cancel();graceful=e==nil
 }
 if s.engine!="xray"||!graceful{_ = s.cmd.Process.Kill()}
 select{case <-s.done:case <-time.After(5*time.Second):return errors.New("Движок не остановился; требуется диагностика")}
 if currentTun==s{currentTun=nil}
 if !waitTunDown()||checkNoTunRoutes()!=nil{recoveryPending=true;tunNotice="Остались маршруты или адаптер NEXUS; требуется диагностика Windows";return errors.New(tunNotice)}
 recoverTunFor(recoveryRoot,disconnectOwner)
 if recoveryPending{return errors.New(recoveryNotice)}
 recoveryPending=false
 recoveryNotice=""
 tunNotice="Туннель остановлен; обычная сеть может быть доступна"
 if !graceful{tunNotice="Движок принудительно остановлен. Проверьте маршруты и DNS Windows."}
 return nil
}
func launchTunLocked(ctx context.Context,root,owner,id,label string,node map[string]any,validateOnly,guarded bool,engine string,probe func(context.Context,*tunSession)(int,error),previous *tunSession,allowRetry bool)error{

 if runtime.GOOS!="windows"{return errors.New("TUN требует Windows")}
 if currentTun!=nil||tunAdapterUp()||(recoveryPending && previous==nil){return errors.New("Сначала отключите текущий TUN или завершите восстановление")}
 var core string;var e error
 if engine=="xray"{core,e=verifiedXrayCore()}else if engine=="mihomo"{core,e=verifiedTunCore()}else{return errors.New("Неизвестный сетевой движок")}
 if e!=nil{return e}
 if e=os.MkdirAll(root,0700);e!=nil{return errors.New("Не удалось подготовить каталог TUN")}
 dir,e:=os.MkdirTemp(root,"tun-");if e!=nil{return errors.New("Не удалось подготовить каталог TUN")}
 owned:=true
 defer func(){if owned{_ = os.RemoveAll(dir)}}()
 lease,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{return e}
 defer lease.Close()
 var token [32]byte;if _,e=rand.Read(token[:]);e!=nil{return e}
 s:=&tunSession{owner:owner,id:id,label:label,dir:dir,controller:lease.Addr().String(),secret:hex.EncodeToString(token[:]),done:make(chan struct{}),engine:engine,guarded:guarded}
 var config []byte
 if engine=="xray"{config,e=xrayConfig(node,lease.Addr().(*net.TCPAddr).Port,s.secret,!guarded)}else{config,e=tunConfig(node,s.controller,s.secret,!guarded)}
 if e!=nil{return e}
 path:=filepath.Join(dir,"config.json")
 if os.WriteFile(path,config,0600)!=nil{return errors.New("Не удалось создать конфигурацию TUN")}
 defer clear(config)
 // -t parses config without enabling the adapter.
 var check *exec.Cmd
 if engine=="xray"{check=exec.CommandContext(ctx,core,"run","-test","-config",path);check.Dir=dir}else{check=exec.CommandContext(ctx,core,"-t","-d",dir,"-f",path)}
 if engine=="mihomo"{check.Env=append(os.Environ(),"SKIP_SYSTEM_IPV6_CHECK=true")}
 if check.Run()!=nil{return errors.New("Выбранный движок отклонил конфигурацию TUN")}
 if validateOnly{return nil}
 var endpoint []string
 if guarded{
  adapters,err:=net.Interfaces();if err!=nil{return err}
  for _,adapter:=range adapters{if strings.EqualFold(adapter.Name,tunDevice){return errors.New("Имя адаптера NEXUS уже занято")}}
  endpoint,e=guardEndpoint(node,engine);if e!=nil{return e}
 }
 dns,e:=physicalDNSDigest();if e!=nil{return e}
 if previous!=nil {
  // Retain the persistent base policy and owner journal. Revoke stale
  // interface permits and verify that the same numeric endpoint still
  // uses the original uplink before starting a replacement core.
  journal,err:=readTunJournal(recoveryRoot)
  if err!=nil||!journal.Guard||journal.Owner!=owner||journal.Engine!=engine||
     filepath.Join(recoveryRoot,journal.RuntimeDir)!=previous.dir||dns!=journal.PhysicalDNS||
     checkNoTunRoutes()!=nil {return errors.New("Исходное состояние сети не подтверждено")}
  uplink,err:=guardedUplink(endpoint[0])
  if err!=nil||uplink!=previous.reconnect.uplink {return errors.New("Исходящий маршрут изменился")}
  if err=checkReconnectBase();err!=nil{
   recoveryNotice=err.Error()
   return err
  }
 }else if allowRetry && guarded && engine=="xray" {
  if uplink,err:=guardedUplink(endpoint[0]);err==nil {
   s.reconnect=&guardedReconnect{node:node,probe:probe,uplink:uplink}
  }
 }
 if e=ctx.Err();e!=nil{return e}
 if e=saveTunJournal(recoveryRoot,dir,owner,engine,dns,guarded);e!=nil{return e}
 recoveryPending=true
 if guarded && previous==nil{
  if e=runTunGuard(append([]string{"arm",core},endpoint...)...);e!=nil{recoverTun(recoveryRoot);return e}
 }
 lease.Close()
 if engine=="xray"{s.cmd=exec.Command(core,"run","-config",path);s.cmd.Dir=filepath.Dir(core);prepareXrayProcess(s.cmd)}else{s.cmd=exec.Command(core,"-d",dir,"-f",path)}
 // The VPN can carry IPv6 over an IPv4-only uplink. Mihomo otherwise
 // drops the configured TUN IPv6 address before it creates the adapter.
 if engine=="mihomo"{s.cmd.Env=append(os.Environ(),"SKIP_SYSTEM_IPV6_CHECK=true")}
 if e=s.cmd.Start();e!=nil{recoverTun(recoveryRoot);return errors.New("Не удалось запустить сетевой движок")}
 release,e:=bindGateway(s.cmd.Process.Pid)
 if e!=nil{_ = s.cmd.Process.Kill();_ = s.cmd.Wait();recoverTun(recoveryRoot);return errors.New("Не удалось привязать движок к службе Windows")}
 owned=false
 currentTun=s
 go func(){
  exitErr:=s.cmd.Wait();release();_ = os.RemoveAll(dir);close(s.done)
  tunMu.Lock();defer tunMu.Unlock()
  handleTunExitLocked(s,exitErr,revokeTunPermits,checkReconnectBase)
 }()
 bound:=false
 readinessError:=errors.New("Не удалось подтвердить адаптер NEXUS")
 for i:=0;i<80;i++{
  select{case <-s.done:currentTun=nil;recoverTun(recoveryRoot);return errors.New("Движок завершился при запуске TUN");case <-ctx.Done():_ = stopTunLocked(s,"");return readinessError;default:}
  if tunAdapterUp(){
   if guarded&&!bound&&previous==nil{
    routes,err:=sampleTunRoutes()
    if err!=nil||!routes.IPv4||!routes.IPv6{readinessError=errors.New("Маршруты IPv4 и IPv6 через NEXUS не подтверждены");time.Sleep(150*time.Millisecond);continue}
    if err=runTunGuard("bind");err!=nil{_ = stopTunLocked(s,"");return err}
    bound=true
   }
   probeCtx,cancel:=context.WithTimeout(ctx,10*time.Second)
   delay,err:=probe(probeCtx,s);cancel()
   if err!=nil{readinessError=err}else{readinessError=errors.New("Маршруты IPv4 и IPv6 через NEXUS не подтверждены")}
   if err==nil&&ctx.Err()==nil{routes,e:=sampleTunRoutes();if e==nil&&routes.IPv4&&routes.IPv6&&ctx.Err()==nil{
    if previous!=nil {
     select{case <-s.done:currentTun=nil;recoverTun(recoveryRoot);return readinessError;default:}
     if err=bindReplacementTun(ctx);err!=nil{_ = stopTunLocked(s,"");return err}
    }
    s.routes=routes;s.delay=delay;s.started=time.Now();s.routeChecked=s.started;s.routeHealthy=true;recoveryPending=false;go monitorTunRoutes(s);tunNotice="Адаптер активен; HTTPS через узел и выбор контрольных маршрутов IPv4/IPv6 подтверждены. Утечки и Kill Switch ещё не проверены.";return nil}}
  }
  time.Sleep(150*time.Millisecond)
 }
 _ = stopTunLocked(s,"")
 return readinessError
}
func readTunState(owner string) map[string]any {
 for {
  if tunMu.TryLock() {
   defer tunMu.Unlock()
   return tunStateLocked(owner)
  }
  if status:=reconnectStatus(owner);status!=nil {
   return status
  }
  // An exiting core can publish a retry while state waits for the lock.
  // Recheck the snapshot instead of queuing behind the replacement.
  time.Sleep(10*time.Millisecond)
 }
}

func tunStateLocked(owner string)map[string]any{
 state:=map[string]any{"active":false,"adapter":tunAdapterUp(),"verifiedRouting":false,"killSwitch":false,"recoveryPending":recoveryPending,"notice":tunNotice}
 if recoveryNotice!=""&&currentTun==nil{state["notice"]=recoveryNotice}
 s:=currentTun
 if s==nil{
  if retry:=pendingTunReconnect;retry!=nil && retry.session.owner==owner {
   state["reconnecting"]=true
   state["experimentalWfpPolicy"]=true
  }
  return state
 }
 select{case <-s.done:return state;default:}
 if s.owner!=owner{state["occupied"]=true;state["notice"]="VPN запущен другим авторизованным аккаунтом";return state}
 state["active"]=tunAdapterUp()&&!s.started.IsZero()&&freshTunRoutes(s,time.Now())
 state["experimentalWfpPolicy"]=s.guarded
 state["nodeID"]=s.id;state["label"]=s.label;state["delay"]=s.delay;state["engine"]=s.engine
 state["routeSampleIPv4"]=s.routes.IPv4;state["routeSampleIPv6"]=s.routes.IPv6
 state["routeHealthy"]=freshTunRoutes(s,time.Now())
 if !s.started.IsZero(){state["seconds"]=int(time.Since(s.started).Seconds())}
 if state["active"]==false{state["notice"]="Маршрут или адаптер не подтверждён. Отключите туннель и проверьте сеть. Kill Switch ещё не активирован."}
 return state
}

// Find the exact selected node in the saved source, and re-fetch it under the
// original owner's authorization. No automatic substitution on provider changes.
func resolveTunNode(ctx context.Context,root,sourceID,nodeID string)(map[string]any,string,error){
 catalogMutex.Lock()
 data,e:=newCatalogStore(root).read()
 catalogMutex.Unlock()
 if e!=nil{return nil,"",e}
 src:=data.find(sourceID)
 if src==nil{return nil,"",errors.New("Подписка не найдена")}
 label:=""
 for _,row:=range src.Rows{if row["id"]==nodeID{label=row["label"];break}}
 if label==""{return nil,"",errors.New("Сервер не найден в сохранённой подписке")}
 _,nodes,_,_,e:=loadNodeCatalog(ctx,root,src.Link,src.DeviceID,true)
 if e!=nil{return nil,"",e}
 node:=nodes[nodeID];if node==nil{return nil,"",errors.New("Сервер изменился; обновите подписку и выберите заново")}
 return node,label,nil
}
func(a *api) vpnTun(w http.ResponseWriter,r *http.Request){
 if !method(w,r,"POST"){return}
 owner,_:=r.Context().Value(catalogOwnerKey{}).(string)
 if owner==""||a.service==nil||!controllerServiceMode{fail(w,403,errors.New("TUN доступен только в авторизованной службе"));return}
 var body struct{Action,SourceID,NodeID string;Consent bool}
 if decode(w,r,&body)!=nil{fail(w,400,errors.New("Неверный запрос TUN"));return}
 if body.Action=="state"{
  send(w,200,readTunState(owner))
  return
 }
 if !body.Consent{fail(w,403,errors.New("Подтвердите сетевую операцию"));return}
 if body.Action!="connect-protected"&&body.Action!="connect"&&body.Action!="disconnect"&&body.Action!="validate"&&body.Action!="validate-xray"&&body.Action!="validate-auto"{fail(w,400,errors.New("Неизвестная операция TUN"));return}
 if body.Action=="disconnect" {
  cancelOwnerTunReconnect(owner)
 }
 desktopLock.Lock();defer desktopLock.Unlock()
 tunMu.Lock();defer tunMu.Unlock()
 if body.Action=="disconnect"{
  cancelTunReconnectLocked(owner)
  if currentTun!=nil{if currentTun.owner!=owner{fail(w,403,errors.New("Туннель принадлежит другому аккаунту"));return};if e:=stopTunLocked(currentTun,owner);e!=nil{fail(w,500,e);return}}
  if recoveryPending{recoverTunFor(recoveryRoot,owner);if recoveryPending{fail(w,409,errors.New(recoveryNotice));return}}
  if tunAdapterUp(){fail(w,409,errors.New("Остался активный адаптер; требуется диагностика Windows"));return}
  send(w,200,tunStateLocked(owner));return
 }
 if currentTun!=nil||gatewayProcess!=nil||tunAdapterUp()||recoveryPending{fail(w,409,errors.New("Отключите действующий VPN или завершите восстановление"));return}
 if body.Action=="connect"||body.Action=="connect-protected"{
  for _,p:=range a.service.Status().Profiles{if p.Connected{fail(w,409,errors.New("Отключите активный профиль WireGuard"));return}}
 }
 root:=catalogOwnerRoot(a.service.Root,owner)
 ctx,cancel:=context.WithTimeout(r.Context(),60*time.Second);defer cancel()
 node,label,e:=resolveTunNode(ctx,root,body.SourceID,body.NodeID)
 if e!=nil{fail(w,400,e);return}
 if body.Action=="validate-xray"{if e=validateXrayTun(ctx,root,node);e!=nil{fail(w,400,e);return};send(w,200,map[string]any{"valid":true,"active":false,"engine":"xray"});return}
 engine:=selectTunEngine(node)
 // Explicit validate remains the Mihomo compatibility check; auto uses
 // exactly the same selector and generated config as the connect action.
 if body.Action=="validate"{engine="mihomo"}
 checkOnly:=body.Action=="validate"||body.Action=="validate-auto"
 e=launchTunLocked(ctx,root,owner,body.NodeID,label,node,checkOnly,body.Action=="connect-protected",engine,tunProbe,nil,true)
 if e!=nil{fail(w,400,e);return}
 if checkOnly{send(w,200,map[string]any{"valid":true,"active":false,"engine":engine});return}
 send(w,200,tunStateLocked(owner))
}
