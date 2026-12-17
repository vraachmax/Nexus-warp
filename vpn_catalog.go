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

// Both modes use the same canonical parser and IDs. Import never starts
// a tunnel, modifies system routes, changes the AI pin or creates a VM.
func loadNodeCatalog(ctx context.Context, root, link string, deviceID, allowGRPCMulti bool) (string, map[string]map[string]any, []map[string]string, catalogDiagnostic, error) {
	normalized, err := vpnhub.NormalizeImport(link)
	if err != nil { return "", nil, nil, catalogDiagnostic{}, err }
	if vpnhub.IsHappEncrypted(normalized) { return "", nil, nil, catalogDiagnostic{}, vpnhub.ErrEncryptedHapp }
	resolved := normalized
	if nexuscrypt.IsLink(normalized) { resolved, err = openCryptSubscription(root,normalized); if err!=nil{return "",nil,nil,catalogDiagnostic{},err} }
	candidates, err := subscriptionCandidates(ctx, root, resolved, deviceID)
	if err != nil && candidates.Reason == "" { return "", nil, nil, catalogDiagnostic{}, err }
	nodes, choices, diagnostic := evaluateCatalog(candidates, allowGRPCMulti)
	if diagnostic.Reason != "" {
		return "", nil, nil, diagnostic, &catalogContentError{diagnostic}
	}
	return normalized, nodes, choices, diagnostic, nil
}

func catalogNodes(lines []string, allowGRPCMulti bool) (map[string]map[string]any, []map[string]string, catalogRejections) {
	nodes := make(map[string]map[string]any)
	choices := []map[string]string{}
	rejected := catalogRejections{}
	for _, line := range lines {
		n, err := desktopNode(line)
		if err != nil {
			switch {
			case errors.Is(err, errMalformedCatalogParameters):
				rejected.MalformedParameters++
			case errors.Is(err, errUnprotectedCatalogSecurity):
				rejected.UnprotectedSecurity++
			case errors.Is(err, errIncompatibleCertificateOptions):
				rejected.IncompatibleCertificateOptions++
			case errors.Is(err, errUnsupportedCatalogSecurity):
				rejected.UnsupportedSecurity++
				if errors.Is(err, errUnsupportedCatalogEncryption) {
					rejected.UnsupportedEncryption++
				}
			case errors.Is(err, errUnsupportedCatalogTransport):
				rejected.UnsupportedTransport++
			default:
				rejected.OtherRejected++
			}
			continue
		}
		if usesGRPCMulti(n) {
			if !allowGRPCMulti {
				rejected.UnsupportedTransport++
				continue
			}
			if _, err := xrayOutbound(n); err != nil {
				rejected.UnsupportedTransport++
				continue
			}
		}
		raw, err := json.Marshal(n)
		if err != nil { rejected.OtherRejected++; continue }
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
	return nodes, choices, rejected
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
 var diagnostic *catalogDiagnostic
 switch body.Action {
 case "import","refresh":
  link,device:=body.Link,body.DeviceID
  if body.Action=="refresh"{
   src:=data.find(body.SourceID)
   if src==nil{fail(w,404,errors.New("Подписка не найдена"));return}
   link,device=src.Link,src.DeviceID
  }
  if device && os.MkdirAll(root,0700)!=nil {writeCatalogError(w,500,"catalog-store",errCatalogStore.Error());return}
  normalized,_,choices,result,e:=loadNodeCatalog(r.Context(),root,link,device,true)
  if e != nil { catalogImportError(w, e); return }
  if e=data.upsert(normalized,device,choices,result.Skipped);e!=nil{writeCatalogError(w,400,"catalog-limit",e.Error());return}
  if e=store.write(data);e!=nil{writeCatalogError(w,500,"catalog-store",errCatalogStore.Error());return}
  diagnostic = &result
 case "remove":
  if !data.remove(body.SourceID){fail(w,404,errors.New("Подписка не найдена"));return}
  if e:=store.write(data);e!=nil{fail(w,500,e);return}
 }
 reply := data.public()
 if diagnostic != nil {reply["diagnostic"] = diagnostic}
 send(w,200,reply)
}


// Keep the VPN Hub diagnostic vocabulary independent of provider messages.
func catalogImportError(w http.ResponseWriter, err error) {
 var fetch *vpnhub.CatalogSubscriptionError
 var content *catalogContentError
 switch {
 case errors.As(err, &content):
  writeCatalogDiagnostic(w, content.diagnostic)
 case errors.Is(err, vpnhub.ErrCatalogBodyLimit):
  writeCatalogDiagnostic(w, catalogDiagnostic{Format: "unknown", Reason: "body-limit"})
 case errors.As(err, &fetch):
  writeCatalogError(w,400, "catalog-fetch", "Не удалось получить подписку. Проверьте её доступность и срок действия")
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
