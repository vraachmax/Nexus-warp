package nexuscrypt
import("encoding/base64";"strings";"testing";"time")
func TestDeviceEnvelope(t *testing.T){
 now:=time.Unix(1800000000,0)
 k,e:=NewDeviceKey();if e!=nil{t.Fatal(e)}
 pub,e:=PublicKey(k);if e!=nil{t.Fatal(e)}
 other,_:=NewDeviceKey()
 const secret="https://example.com/sub?token=private"
 token,e:=Seal(pub,secret,now,now.Add(time.Hour));if e!=nil{t.Fatal(e)}
 if strings.Contains(token,"private"){t.Fatal("plaintext token")}
 got,e:=Open(k,token,now);if e!=nil||got!=secret{t.Fatal("roundtrip")}
 if _,e=Open(other,token,now);e==nil{t.Fatal("wrong device accepted")}
 if _,e=Open(k,token,now.Add(time.Hour));e==nil{t.Fatal("expired envelope accepted")}
 raw,_:=base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token,Prefix))
 for _,i:=range []int{1,34,42,len(raw)-1}{
  cp:=append([]byte(nil),raw...);cp[i]^=1
  if _,e=Open(k,Prefix+base64.RawURLEncoding.EncodeToString(cp),now);e==nil{t.Fatal("tampered envelope accepted")}
 }
 next,_:=Seal(pub,secret,now,now.Add(time.Hour));if next==token{t.Fatal("nonce/key reuse")}
 if _,e=Seal(pub,secret,now,now.Add(91*24*time.Hour));e==nil{t.Fatal("excessive lifetime")}
}
