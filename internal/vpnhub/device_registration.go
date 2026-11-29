package vpnhub

import (
 "context"
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "runtime"
 "strings"
 "sync"
)

type registrationKey struct{}
type registration struct { origin, id string }
var registrationMu sync.Mutex

// WithDeviceRegistration creates a stable, provider-scoped NEXUS identity.
// It is opt-in, never copies another client's identity, and does not read hardware serials.
func WithDeviceRegistration(ctx context.Context, root, link string) (context.Context, error) {
 if root == "" { return ctx, errors.New("Не найден локальный профиль NEXUS") }
 d, err := InspectLink(link)
 if err != nil || d.Kind != "subscription" { return ctx, ErrSubscription }
 u, err := url.Parse(link)
 if err != nil { return ctx, ErrSubscription }
 origin := strings.ToLower(u.Scheme+"://"+u.Host)
 registrationMu.Lock()
 defer registrationMu.Unlock()
 path := filepath.Join(root, "subscription-device.seed")
 seed, err := os.ReadFile(path)
 if os.IsNotExist(err) {
  seed = make([]byte,32)
  if _,err=rand.Read(seed);err!=nil { return ctx,errors.New("Не удалось создать идентификатор NEXUS") }
  f,e:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
  if e!=nil { return ctx,errors.New("Не удалось сохранить идентификатор NEXUS") }
  _,e=f.Write(seed); ce:=f.Close()
  if e!=nil || ce!=nil { _=os.Remove(path); return ctx,errors.New("Не удалось сохранить идентификатор NEXUS") }
 } else if err!=nil || len(seed)!=32 { return ctx,errors.New("Не удалось прочитать идентификатор NEXUS") }
 defer clear(seed)
 mac:=hmac.New(sha256.New,seed)
 mac.Write([]byte("nexus-subscription-v1:"+origin))
 id:=hex.EncodeToString(mac.Sum(nil))
 return context.WithValue(ctx,registrationKey{},registration{origin,id}),nil
}

func applyDeviceRegistration(req *http.Request) {
 r,ok:=req.Context().Value(registrationKey{}).(registration)
 if !ok || r.origin!=strings.ToLower(req.URL.Scheme+"://"+req.URL.Host) { return }
 req.Header.Set("X-HWID",r.id)
 req.Header.Set("X-Device-OS",runtime.GOOS)
 req.Header.Set("X-Device-Model","NEXUS")
}
