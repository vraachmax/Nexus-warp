package main

import (
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/url"
 "os"
 "path/filepath"
 "sync"
 "time"
)

const maxCatalogBytes = 8 << 20
const maxCatalogSources = 32
const maxCatalogRows = 2000
var catalogMutex sync.Mutex
var errCatalogStore = errors.New("Не удалось прочитать или сохранить защищённый каталог VPN")

type savedCatalog struct { Version int; Sources []savedSource }
type savedSource struct {
 ID, Link string
 DeviceID bool
 Rows []map[string]string
 Skipped int
 Updated string
}
type catalogStore struct {
 root string
 crypt func([]byte,bool)([]byte,error)
}

func catalogOwnerRoot(root,owner string)string{
 hash:=sha256.Sum256([]byte(owner))
 return filepath.Join(root,"vpn-catalogs",hex.EncodeToString(hash[:]))
}
func newCatalogStore(root string)catalogStore{return catalogStore{root:root,crypt:protectLink}}
func (s catalogStore) read()(savedCatalog,error){
 data:=savedCatalog{Version:1,Sources:[]savedSource{}}
 f,err:=os.Open(filepath.Join(s.root,"catalog.dpapi"))
 if os.IsNotExist(err){return data,nil}
 if err!=nil{return data,errCatalogStore}
 defer f.Close()
 encrypted,err:=io.ReadAll(io.LimitReader(f,maxCatalogBytes+1))
 if err!=nil||len(encrypted)>maxCatalogBytes{return data,errCatalogStore}
 plain,err:=s.crypt(encrypted,true)
 if err!=nil{return data,errCatalogStore}
 defer clear(plain)
 if json.Unmarshal(plain,&data)!=nil||data.Version!=1||data.validate()!=nil{return data,errCatalogStore}
 return data,nil
}
func (s catalogStore) write(data savedCatalog)error{
 if err:=data.validate();err!=nil{return err}
 plain,err:=json.Marshal(data)
 if err!=nil||len(plain)>maxCatalogBytes{return errCatalogStore}
 defer clear(plain)
 encrypted,err:=s.crypt(plain,false)
 if err!=nil||len(encrypted)>maxCatalogBytes{return errCatalogStore}
 if os.MkdirAll(s.root,0700)!=nil{return errCatalogStore}
 f,err:=os.CreateTemp(s.root,"catalog-*.tmp")
 if err!=nil{return errCatalogStore}
 defer os.Remove(f.Name())
 _,err=f.Write(encrypted)
 if err==nil{err=f.Sync()}
 closeErr:=f.Close()
 if err!=nil||closeErr!=nil{return errCatalogStore}
 if os.Rename(f.Name(),filepath.Join(s.root,"catalog.dpapi"))!=nil{return errCatalogStore}
 return nil
}
func (d savedCatalog) validate()error{
 if len(d.Sources)>maxCatalogSources{return errors.New("Достигнут лимит подписок (32)")}
 count:=0
 for _,s:=range d.Sources{
  count+=len(s.Rows)
  if len(s.ID)!=32||s.Link==""||len(s.Rows)==0{return errCatalogStore}
 }
 if count>maxCatalogRows{return errors.New("Достигнут лимит сохранённых серверов (2000)")}
 return nil
}
func (d *savedCatalog)find(id string)*savedSource{
 for i:=range d.Sources{if d.Sources[i].ID==id{return &d.Sources[i]}}
 return nil
}
func (d *savedCatalog)upsert(link string,device bool,rows []map[string]string,skipped int)error{
 for i:=range d.Sources{
  if d.Sources[i].Link==link {
   d.Sources[i].Rows=rows;d.Sources[i].DeviceID=device;d.Sources[i].Skipped=skipped;d.Sources[i].Updated=time.Now().UTC().Format(time.RFC3339)
   return d.validate()
  }
 }
 var id [16]byte
 if _,err:=rand.Read(id[:]);err!=nil{return errCatalogStore}
 d.Sources=append(d.Sources,savedSource{ID:hex.EncodeToString(id[:]),Link:link,DeviceID:device,Rows:rows,Skipped:skipped,Updated:time.Now().UTC().Format(time.RFC3339)})
 return d.validate()
}
func (d *savedCatalog)remove(id string)bool{
 for i:=range d.Sources{if d.Sources[i].ID==id{d.Sources=append(d.Sources[:i],d.Sources[i+1:]...);return true}}
 return false
}
func (d savedCatalog)public()map[string]any{
 rows:=[]map[string]string{}
 sources:=[]map[string]any{}
 seen:=map[string]bool{}
 skipped:=0
 for _,s:=range d.Sources{
  // Host and scheme only, never the credential-bearing URL.
  label:="VPN-подписка"
  if u,e:=url.Parse(s.Link);e==nil && u.Scheme=="https"{label=u.Hostname()}else if e==nil&&u.Scheme=="nexus"{label="NEXUS Crypt"}
  sources=append(sources,map[string]any{"id":s.ID,"label":label,"count":len(s.Rows),"updated":s.Updated,"deviceID":s.DeviceID})
  skipped+=s.Skipped
  for _,r:=range s.Rows{
   if seen[r["id"]]{continue}
   seen[r["id"]]=true
   engine:=r["engine"];if engine!="xray"&&engine!="mihomo"{engine="auto"}
   rows=append(rows,map[string]string{"id":r["id"],"label":r["label"],"protocol":r["protocol"],"sourceID":s.ID,"engine":engine})
  }
 }
 return map[string]any{"nodes":rows,"sources":sources,"skippedByEngine":skipped,"connected":false,"summary":fmt.Sprintf("Подписок: %d · серверов: %d",len(sources),len(rows))}
}
