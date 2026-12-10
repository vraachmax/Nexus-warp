package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode"
	"nexus-connect/internal/vpnhub"
	"nexus-connect/internal/nexuscrypt"
)

var errNoCatalogNodes = errors.New("Нет поддерживаемых сетевым движком узлов")

// Both modes use the same canonical parser and IDs. Import never starts
// a tunnel, modifies system routes, changes the AI pin or creates a VM.
func loadNodeCatalog(ctx context.Context, root, link string, deviceID bool) (string, map[string]map[string]any, []map[string]string, int, error) {
	normalized, err := vpnhub.NormalizeImport(link)
	if err != nil { return "", nil, nil, 0, err }
	if vpnhub.IsHappEncrypted(normalized) { return "", nil, nil, 0, vpnhub.ErrEncryptedHapp }
	resolved := normalized
	if nexuscrypt.IsLink(normalized) { resolved, err = openCryptSubscription(root,normalized); if err!=nil{return "",nil,nil,0,err} }
	descriptor, err := vpnhub.InspectLink(resolved)
	if err != nil { return "", nil, nil, 0, err }
	lines := []string{resolved}
 skippedFormat := 0
	if descriptor.Kind == "subscription" {
		if deviceID {
			ctx, err = vpnhub.WithDeviceRegistration(ctx, root, resolved)
			if err != nil { return "", nil, nil, 0, err }
		}
		lines, skippedFormat, err = vpnhub.CatalogSubscriptionNodes(ctx, resolved)
		if err != nil { return "", nil, nil, 0, err }
	}
	nodes, choices, skipped := catalogNodes(lines)
 skipped += skippedFormat
	if len(nodes) == 0 { return "", nil, nil, skipped, errNoCatalogNodes }
	return normalized, nodes, choices, skipped, nil
}

func catalogNodes(lines []string) (map[string]map[string]any, []map[string]string, int) {
	nodes := make(map[string]map[string]any)
	choices := []map[string]string{}
	skipped := 0
	for _, line := range lines {
		n, err := desktopNode(line)
		if err != nil { skipped++; continue }
		raw, err := json.Marshal(n)
		if err != nil { skipped++; continue }
		id := fmt.Sprintf("%x", sha256.Sum256(raw))
		if nodes[id] != nil { continue }
		nodes[id] = n
		u, _ := url.Parse(line)
		label := fmt.Sprintf("%v:%v", n["server"], n["port"])
		if u != nil && u.Fragment != "" {
			// The provider-supplied name is a display label, not a verified location.
			name := strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) { return -1 }
				return r
			}, u.Fragment)
			runes := []rune(name)
			if len(runes) > 100 { name = string(runes[:100]) }
			if name != "" { label = name + " · " + label }
		}
		choices = append(choices, map[string]string{"id":id, "label":label, "protocol":fmt.Sprint(n["type"]),"engine":selectTunEngine(n)})
	}
	return nodes, choices, skipped
}

// Persistent catalog actions are scoped to the authenticated Windows broker account.
func (a *api) vpnCatalog(w http.ResponseWriter, r *http.Request) {
 if !method(w,r,"POST"){return}
 var body struct { Action,Link,SourceID string; Consent,DeviceID bool }
 if err:=decode(w,r,&body);err!=nil{fail(w,400,errors.New("Неверный запрос каталога"));return}
 switch body.Action {
 case "import":
  if !body.Consent || strings.TrimSpace(body.Link)=="" {fail(w,400,errors.New("Подтвердите импорт и введите ссылку"));return}
 case "list":
 case "crypt-key":
  if !body.Consent {fail(w,403,errors.New("Подтвердите создание ключа устройства"));return}
 case "refresh":
  if !body.Consent || body.SourceID=="" {fail(w,400,errors.New("Выберите подписку для обновления"));return}
 case "remove":
  if !body.Consent || body.SourceID=="" {fail(w,400,errors.New("Подтвердите удаление подписки"));return}
 default: fail(w,400,errors.New("Неизвестная операция каталога"));return
 }
 owner,_:=r.Context().Value(catalogOwnerKey{}).(string)
 if owner=="" || a.service==nil {fail(w,403,errors.New("Каталог доступен только через авторизованную службу Windows"));return}
 root:=catalogOwnerRoot(a.service.Root,owner)
 if body.Action=="crypt-key"{key,e:=cryptPublicKey(root);if e!=nil{fail(w,500,e);return};send(w,200,map[string]string{"publicKey":key,"format":"nexus://crypt1/"});return}
 catalogMutex.Lock()
 defer catalogMutex.Unlock()
 store:=newCatalogStore(root)
 data,err:=store.read()
 if err!=nil{writeCatalogError(w,500,"catalog-store","Не удалось прочитать защищённый каталог VPN");return}
 switch body.Action {
 case "import","refresh":
  link,device:=body.Link,body.DeviceID
  if body.Action=="refresh"{
   src:=data.find(body.SourceID)
   if src==nil{fail(w,404,errors.New("Подписка не найдена"));return}
   link,device=src.Link,src.DeviceID
  }
  if device && os.MkdirAll(root,0700)!=nil {writeCatalogError(w,500,"catalog-store",errCatalogStore.Error());return}
  normalized,_,choices,skipped,e:=loadNodeCatalog(r.Context(),root,link,device)
  if e != nil { catalogImportError(w, e); return }
  if e=data.upsert(normalized,device,choices,skipped);e!=nil{writeCatalogError(w,400,"catalog-limit",e.Error());return}
  if e=store.write(data);e!=nil{writeCatalogError(w,500,"catalog-store",errCatalogStore.Error());return}
 case "remove":
  if !data.remove(body.SourceID){fail(w,404,errors.New("Подписка не найдена"));return}
  if e:=store.write(data);e!=nil{fail(w,500,e);return}
 }
 send(w,200,data.public())
}


// Keep the VPN Hub diagnostic vocabulary independent of provider messages.
func catalogImportError(w http.ResponseWriter, err error) {
 var subscription *vpnhub.CatalogSubscriptionError
 switch {
 case errors.As(err, &subscription) && subscription.Phase == "fetch":
  writeCatalogError(w,400, "catalog-fetch", "Не удалось получить подписку. Проверьте её доступность и срок действия")
 case errors.Is(err, errNoCatalogNodes) || subscription != nil:
  writeCatalogError(w,400, "catalog-content", "Подписка пуста или не содержит поддерживаемых серверов")
 case errors.Is(err, vpnhub.ErrEncryptedHapp):
  writeCatalogError(w,400, "catalog-format", "Запросите у провайдера совместимую ссылку подписки")
 default:
  writeCatalogError(w,400, "catalog-input", "Проверьте ссылку и параметры импорта")
 }
}

func catalogError(status int, code, message string) controllerResponse {
 body, _ := json.Marshal(map[string]string{"code": code, "error": message})
 return controllerResponse{Status: status, Body: body}
}

func writeCatalogError(w http.ResponseWriter, status int, code, message string) {
 send(w, status, map[string]string{"code": code, "error": message})
}
