// Package nexuscrypt implements device-bound encrypted subscription invitations.
// This is an envelope format, not a VPN protocol and not issuer authentication.
package nexuscrypt

import (
 "crypto/aes"
 "crypto/cipher"
 "crypto/ecdh"
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha256"
 "encoding/base64"
 "encoding/binary"
 "errors"
 "strings"
 "time"
)

const Prefix="nexus://crypt1/"
const MaxLink=16384
const maxLifetime=90*24*time.Hour
var ErrEnvelope=errors.New("NEXUS Crypt: неверная, просроченная или предназначенная другому устройству ссылка")
var enc=base64.RawURLEncoding

func NewDeviceKey()([]byte,error){
 k,e:=ecdh.X25519().GenerateKey(rand.Reader);if e!=nil{return nil,e};return k.Bytes(),nil
}
func PublicKey(private []byte)(string,error){
 k,e:=ecdh.X25519().NewPrivateKey(private);if e!=nil{return "",ErrEnvelope};return enc.EncodeToString(k.PublicKey().Bytes()),nil
}
func IsLink(s string)bool{return strings.HasPrefix(s,Prefix)}
// RFC 5869 HKDF-SHA256, one output block (32 bytes), domain-separated.
func key(shared,ephemeral,recipient []byte)[]byte{
 salt:=sha256.Sum256(append(append([]byte("NEXUS-Crypt-v1\x00"),ephemeral...),recipient...))
 extract:=hmac.New(sha256.New,salt[:]);extract.Write(shared);prk:=extract.Sum(nil);defer clear(prk)
 expand:=hmac.New(sha256.New,prk);expand.Write([]byte("nexus subscription envelope AES-256-GCM"));expand.Write([]byte{1});return expand.Sum(nil)
}
func aead(shared,ephemeral,recipient []byte)(cipher.AEAD,error){
 k:=key(shared,ephemeral,recipient);defer clear(k)
 b,e:=aes.NewCipher(k);if e!=nil{return nil,e};return cipher.NewGCM(b)
}
// Seal encrypts for the recipient public key. The caller must authenticate that
// key separately and must enforce provider-side expiry/revocation independently.
func Seal(recipient string,link string,now,expires time.Time)(string,error){
 if len(link)==0||len(link)>11000||!expires.After(now)||expires.Sub(now)>maxLifetime{return "",ErrEnvelope}
 rb,e:=enc.DecodeString(recipient);if e!=nil||len(rb)!=32{return "",ErrEnvelope}
 pk,e:=ecdh.X25519().NewPublicKey(rb);if e!=nil{return "",ErrEnvelope}
 ephemeral,e:=ecdh.X25519().GenerateKey(rand.Reader);if e!=nil{return "",ErrEnvelope}
 shared,e:=ephemeral.ECDH(pk);if e!=nil{return "",ErrEnvelope};defer clear(shared)
 ep:=ephemeral.PublicKey().Bytes()
 a,e:=aead(shared,ep,rb);if e!=nil{return "",ErrEnvelope}
 // Version, ephemeral public key, expiry, nonce, authenticated ciphertext.
 header:=make([]byte,1+32+8+a.NonceSize());header[0]=1;copy(header[1:33],ep)
 binary.BigEndian.PutUint64(header[33:41],uint64(expires.Unix()))
 if _,e=rand.Read(header[41:]);e!=nil{return "",ErrEnvelope}
 payload:=a.Seal(nil,header[41:],[]byte(link),header)
 result:=Prefix+enc.EncodeToString(append(header,payload...))
 if len(result)>MaxLink{return "",ErrEnvelope}
 return result,nil
}
func Open(private []byte,token string,now time.Time)(string,error){
 if !IsLink(token)||len(token)>MaxLink{return "",ErrEnvelope}
 raw,e:=enc.Strict().DecodeString(strings.TrimPrefix(token,Prefix))
 if e!=nil||len(raw)<53+16+1||raw[0]!=1{return "",ErrEnvelope}
 k,e:=ecdh.X25519().NewPrivateKey(private);if e!=nil{return "",ErrEnvelope}
 ep,e:=ecdh.X25519().NewPublicKey(raw[1:33]);if e!=nil{return "",ErrEnvelope}
 shared,e:=k.ECDH(ep);if e!=nil{return "",ErrEnvelope};defer clear(shared)
 a,e:=aead(shared,raw[1:33],k.PublicKey().Bytes());if e!=nil{return "",ErrEnvelope}
 plain,e:=a.Open(nil,raw[41:53],raw[53:],raw[:53]);if e!=nil{return "",ErrEnvelope};defer clear(plain)
 expiry:=binary.BigEndian.Uint64(raw[33:41])
 if expiry>uint64(now.Add(maxLifetime).Unix())||expiry<=uint64(now.Unix())||len(plain)>11000{return "",ErrEnvelope}
 return string(plain),nil
}
