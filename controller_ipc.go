package main

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "errors"
)

var controllerServiceMode bool

type controllerRequest struct {
 Path string `json:"path"`
 Method string `json:"method"`
 Body json.RawMessage `json:"body"`
}
type controllerResponse struct {
 Status int `json:"status"`
 Body json.RawMessage `json:"body"`
}

// The IPC transport is authenticated by the OS. No browser token, arbitrary URL,
// shell command, or filesystem forwarding is exposed.
func controllerDispatch(a *api, request controllerRequest) controllerResponse { return controllerDispatchScoped(a,request,"") }

type catalogOwnerKey struct{}
func controllerDispatchScoped(a *api, request controllerRequest, owner string) controllerResponse {
 var handler http.HandlerFunc
 switch request.Path {
 case "api/status": handler=a.status
 case "api/profiles": handler=a.profiles
 case "api/connect": handler=a.connect
 case "api/disconnect": handler=a.disconnect
 case "api/subscription-preview": handler=a.subscriptionPreview
 case "api/vpn-catalog": handler=a.vpnCatalog
 case "api/vpn-tun": handler=a.vpnTun
 case "api/desktop-space":
  var action struct { Action string }
  if json.Unmarshal(request.Body,&action)!=nil { return controllerError(400,"Неверная операция") }
  switch action.Action {
  case "preflight","state","nodes","open","stop","forget","reset-exit","backups","backup","restore","enable-hyperv":
   handler=a.desktopSpace
  default: return controllerError(403,"Операция недоступна в службе")
  }
 default: return controllerError(404,"Неизвестная операция")
 }
 if request.Method!="GET" && request.Method!="POST" {return controllerError(405,"Неверный метод")}
 if len(request.Body)>24000 {return controllerError(413,"Запрос слишком велик")}
 r,err:=http.NewRequest(request.Method,"http://controller/"+request.Path,bytes.NewReader(request.Body))
 if err!=nil {return controllerError(400,"Неверный запрос")}
 w:=httptest.NewRecorder()
 if owner!="" {r=r.WithContext(context.WithValue(r.Context(),catalogOwnerKey{},owner))}
 handler(w,r)
 res:=w.Result();defer res.Body.Close()
 return controllerReadResponse(request.Path,res.StatusCode,res.Body)
}
func controllerReadResponse(path string, status int, r io.Reader) controllerResponse {
 limit := int64(1 << 20)
 if path == "api/vpn-catalog" {
  // The public projection adds a source ID to each stored row.
  limit = maxCatalogBytes + (256 << 10)
 }
 body, err := io.ReadAll(io.LimitReader(r, limit+1))
 if err != nil || int64(len(body)) > limit || !json.Valid(body) {
  if path == "api/vpn-catalog" {
   return catalogError(500, "catalog-reply", "Не удалось прочитать ответ каталога")
  }
  return controllerError(500, "Ошибка ответа контроллера")
 }
 return controllerResponse{Status:status,Body:body}
}
func controllerError(code int,message string) controllerResponse {
 b,_:=json.Marshal(map[string]string{"error":message})
 return controllerResponse{Status:code,Body:b}
}
func readControllerRequest(r io.Reader) (controllerRequest,error) {
 var req controllerRequest
 dec:=json.NewDecoder(io.LimitReader(r,32768))
 dec.DisallowUnknownFields()
 if err:=dec.Decode(&req);err!=nil{return req,err}
 if req.Path=="" {return req,errors.New("empty path")}
 return req,nil
}
