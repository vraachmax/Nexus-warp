package main

import (
 "encoding/json"
 "errors"
 "os"
 "path/filepath"
 "time"
)

// Only record ownership of NEXUS's own runtime directory; never persist
// arbitrary interface commands, credentials, routes or provider config.
type tunJournal struct {Version int; RuntimeDir,Owner,Engine string; Started time.Time; PhysicalDNS string `json:",omitempty"`; Guard bool `json:",omitempty"`}
var recoveryRoot string
var recoveryPending bool
var recoveryNotice string
func journalPath(root string)string{return filepath.Join(root,"tun-session.json")}
func saveTunJournal(root,dir,owner,engine,dns string,guard bool)error{
 if root==""{return errors.New("Нет каталога восстановления TUN")}
 rel,e:=filepath.Rel(root,dir);if e!=nil||!validTunRuntime(rel){return errors.New("Неверный каталог TUN")}
 version:=2;if guard{version=3}
 raw,e:=json.Marshal(tunJournal{version,rel,owner,engine,time.Now().UTC(),dns,guard});if e!=nil{return e}
 return writeSubscription(journalPath(root),raw)
}
func validTunRuntime(rel string)bool{
 // Paths consist only of vpn-catalogs/<SHA256 owner>/tun-<decimal random suffix>.
 p:=filepath.ToSlash(rel)
 const prefix="vpn-catalogs/"
 if len(p)<len(prefix)+64+6||p[:len(prefix)]!=prefix{return false}
 rest:=p[len(prefix):]
 for _,c:=range rest[:64]{if !(c>='0'&&c<='9'||c>='a'&&c<='f'){return false}}
 if rest[64:69]!="/tun-"{return false}
 for _,c:=range rest[69:]{if c<'0'||c>'9'{return false}}
 return len(rest)>69
}
func readTunJournal(root string)(tunJournal,error){
 var j tunJournal
 b,e:=os.ReadFile(journalPath(root));if e!=nil{return j,e}
 if len(b)>4096||json.Unmarshal(b,&j)!=nil||(j.Version!=1&&((j.Version!=2&&j.Version!=3)||len(j.PhysicalDNS)!=64))||(j.Guard!=(j.Version==3))||!validTunRuntime(j.RuntimeDir)||(j.Engine!="xray"&&j.Engine!="mihomo"){return j,errors.New("Повреждён журнал TUN")}
 return j,nil
}
func clearTunJournal(root string)error{
 e:=os.Remove(journalPath(root));if os.IsNotExist(e){return nil};return e
}
// Caller holds tunMu (or runs during service initialization).
// No global reset, no deletion of another adapter, no forced DNS changes.
func recoverTun(root string){recoverTunFor(root,"")}
func recoverTunFor(root,disconnectOwner string){
 recoverTunWithRevoke(root, disconnectOwner, revokeTunPermits)
}
func revokeTunPermits() error {
 if err:=runTunGuard("revoke-tun");err!=nil{
  return errors.New("Не удалось проверить отзыв разрешения TUN. Требуется восстановление владельцем.")
 }
 return nil
}

// True only for a guarded journal whose interface permits were revoked.
func recoverTunWithRevoke(root, disconnectOwner string, revoke func() error) (revoked bool) {
 recoveryRoot=root
 j,e:=readTunJournal(root)
 if e!=nil {
  missing:=os.IsNotExist(e)
  count,inspectErr:=registeredGuardFilters()
  recoveryPending=true
  if inspectErr!=nil {recoveryNotice="Не удалось проверить фильтры WFP NEXUS. Повторите восстановление.";return false}
  if count>0 {
   if runTunGuard("revoke-tun")!=nil {recoveryNotice="Не удалось отозвать разрешение интерфейса WFP NEXUS. Требуется восстановление администратором.";return false}
   recoveryNotice="Обнаружены фильтры WFP NEXUS без доступного журнала владельца. Требуется аварийное восстановление администратором."
   return false
  }
  if missing {recoveryPending=false;recoveryNotice="";return false}
  recoveryNotice="Журнал аварии повреждён; требуется диагностика."
  return false
 }
 recoveryPending=true
 if j.Guard && (disconnectOwner=="" || disconnectOwner!=j.Owner){
  if disconnectOwner!="" {
   recoveryNotice="Защищённая сессия прервана. Для снятия правил WFP требуется отключение владельцем."
   return false
  }
  if err:=revoke();err!=nil{
   recoveryNotice=err.Error()
   return false
  }
  recoveryNotice="Защищённая сессия прервана. Для снятия правил WFP требуется отключение владельцем."
  return true
 }
 if tunAdapterUp(){recoveryNotice="После аварии остался активный адаптер NEXUS. Требуется диагностика; новое подключение заблокировано.";return false}
 // Check best routes for remnants on the NEXUS alias before deleting secrets.
 if e=checkNoTunRoutes();e!=nil{recoveryNotice="После аварии не удалось подтвердить очистку маршрутов NEXUS. Новое подключение заблокировано.";return false}
 if j.Version>=2{
  current,err:=physicalDNSDigest()
  if err!=nil||current!=j.PhysicalDNS{recoveryNotice="DNS физических интерфейсов отличается от исходного или недоступен. Проверьте конфигурацию сети и повторите отключение.";return false}
 }
 if e=os.RemoveAll(filepath.Join(root,j.RuntimeDir));e!=nil{recoveryNotice="Не удалось удалить временную конфигурацию NEXUS.";return false}
 if j.Guard && runTunGuard("clear")!=nil{recoveryNotice="Не удалось снять правила WFP NEXUS. Повторите отключение.";return false}
 if e=clearTunJournal(root);e!=nil{recoveryNotice="Не удалось удалить журнал восстановления.";return false}
 recoveryPending=false
 recoveryNotice="Обнаружена аварийная остановка. Временная конфигурация удалена; активный адаптер и маршруты NEXUS не обнаружены. Исходная сеть и DNS требуют проверки."
 return false
}
