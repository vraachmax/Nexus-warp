package vpnhub
import ("encoding/base64"; "net/http"; "net/url"; "testing"; "errors")
func TestMixedSubscription(t *testing.T) {
	raw := "\uFEFF#profile-title: example\nunknown://example\nvless://secret@example.net:443#Frankfurt DE\ntrojan://secret@example.net:443"
	for _, body := range []string{raw, base64.StdEncoding.EncodeToString([]byte(raw))} {
		p,e:=InspectSubscriptionBody(body)
		if e!=nil || p.Format!="share-links" || p.Skipped!=1 || p.Protocols["vless"]!=1 || p.Protocols["trojan"]!=1 {t.Fatal(p,e)}
		lines,e:=subscriptionLines(body); if e!=nil || len(lines)!=2 {t.Fatal(len(lines),e)}
	}
}
func TestJSONPreviewNotExecution(t *testing.T) {
	raw := `[{"outbounds":[{"protocol":"vless"},{"protocol":"freedom"}]},{"outbounds":[{"protocol":"trojan"}]}]`
	p,e:=InspectSubscriptionBody(raw)
	if e!=nil || p.Format!="xray-json" || p.Protocols["vless"]!=1 || p.Protocols["trojan"]!=1 || p.Protocols["freedom"]!=0 {t.Fatal(p,e)}
	if _,e=subscriptionLines(raw); !errors.Is(e,ErrXrayJSON) {t.Fatal(e)}
}
func TestSubscriptionRedirectPolicy(t *testing.T) {
	original,_:=http.NewRequest("GET","https://example.com/sub/secret",nil)
	for _,tc:=range []struct{target string;allowed bool}{{"https://example.com/new",true},{"https://other.example/new",false},{"http://example.com/new",false},{"https://127.0.0.1/new",false}} {
		u,_:=url.Parse(tc.target)
		req:=&http.Request{URL:u,Header:http.Header{"Referer":[]string{original.URL.String()}}}
		e:=checkSubscriptionRedirect(req,[]*http.Request{original})
		if (e==nil)!=tc.allowed {t.Fatal(tc.target,e)}
		if tc.allowed && req.Header.Get("Referer")!="" {t.Fatal("token leak")}
	}
}
