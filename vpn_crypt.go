package main
import("errors";"io";"os";"path/filepath";"sync";"time";"nexus-connect/internal/nexuscrypt";"nexus-connect/internal/vpnhub")
var cryptDeviceMu sync.Mutex
var errCryptKey=errors.New("NEXUS Crypt: ключ устройства недоступен; создайте публичный ключ в VPN Hub")
func cryptDeviceKey(root string,create bool)([]byte,error){
 cryptDeviceMu.Lock();defer cryptDeviceMu.Unlock()
 path:=filepath.Join(root,"nexus-crypt-key.dpapi")
 f,e:=os.Open(path)
 if e==nil{
  defer f.Close()
  blob,e:=io.ReadAll(io.LimitReader(f,65537));if e!=nil||len(blob)>65536{return nil,errCryptKey}
  raw,e:=protectLink(blob,true);if e!=nil||len(raw)!=32{clear(raw);return nil,errCryptKey};return raw,nil
 }
 if !create||!os.IsNotExist(e){return nil,errCryptKey}
 if os.MkdirAll(root,0700)!=nil{return nil,errCryptKey}
 raw,e:=nexuscrypt.NewDeviceKey();if e!=nil{return nil,errCryptKey}
 blob,e:=protectLink(raw,false);if e!=nil{clear(raw);return nil,errCryptKey}
 if e=writeSubscription(path,blob);e!=nil{clear(raw);return nil,errCryptKey}
 return raw,nil
}
func cryptPublicKey(root string)(string,error){
 raw,e:=cryptDeviceKey(root,true);if e!=nil{return "",e};defer clear(raw)
 return nexuscrypt.PublicKey(raw)
}
func openCryptSubscription(root,token string)(string,error){
 raw,e:=cryptDeviceKey(root,false);if e!=nil{return "",e};defer clear(raw)
 inner,e:=nexuscrypt.Open(raw,token,time.Now());if e!=nil{return "",e}
 inner,e=vpnhub.NormalizeImport(inner);if e!=nil||nexuscrypt.IsLink(inner)||vpnhub.IsHappEncrypted(inner){return "",nexuscrypt.ErrEnvelope}
 return inner,nil
}
