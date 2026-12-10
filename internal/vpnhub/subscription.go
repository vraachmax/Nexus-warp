package vpnhub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"unicode"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

var ErrSubscription = errors.New("подписка недоступна или содержит неподдерживаемые данные")

const maxSubscription = 1 << 20

var ErrXrayJSON = errors.New("Провайдер вернул Xray JSON. Для подключения требуется адаптер Xray; конфигурация не запущена.")

// SubscriptionPreview describes format and metadata, never raw credentials.
type SubscriptionPreview struct {
	Format string `json:"format"`
	Protocols map[string]int `json:"protocols"`
	Skipped int `json:"skipped"`
	UserInfo string `json:"userinfo,omitempty"`
	UpdateInterval string `json:"updateInterval,omitempty"`
}

// PublicAddress excludes special-purpose ranges as well as private networks.
func PublicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2002::/16", "3fff::/20", "fec0::/10"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

// FetchPreview intentionally retains neither the URL nor credentials. It returns
// protocol counts only, not a claim that any endpoint is valid or connected.
func FetchPreview(ctx context.Context, link string) (map[string]int, error) {
	normalized, e := NormalizeImport(link)
	if e != nil {
		return nil, e
	}
	if IsHappEncrypted(normalized) {
		return nil, ErrEncryptedHapp
	}
	desc, e := InspectLink(normalized)
	if e != nil {
		return nil, e
	}
	if desc.Kind == "single-node" {
		return map[string]int{desc.Protocol: 1}, nil
	}
	preview, err := FetchDetails(ctx, normalized)
	if err != nil { return nil, err }
	return preview.Protocols, nil
}

func fetchSubscription(ctx context.Context, link string) (string, error) {
	body, _, err := fetchSubscriptionResponse(ctx, link)
	return body, err
}

func fetchSubscriptionResponse(ctx context.Context, link string) (string, http.Header, error) {
	d, err := InspectLink(link)
	if err != nil || d.Kind != "subscription" {
		return "", nil, ErrSubscription
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, ErrSubscription
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(addresses) == 0 {
				return nil, ErrSubscription
			}
			for _, ip := range addresses {
				if !PublicAddress(ip) {
					return nil, ErrSubscription
				}
			}
			// Dial the validated IP, never resolve the hostname a second time.
			dialer := net.Dialer{Timeout: 5 * time.Second}
			for _, ip := range addresses {
				conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if err == nil { return conn, nil }
			}
			return nil, ErrSubscription
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: checkSubscriptionRedirect}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSpace(link), nil)
	if err != nil {
		return "", nil, ErrSubscription
	}
	req.Header.Set("User-Agent", "NEXUS/0.6")
	req.Header.Set("Accept", "text/plain, application/json, */*")
	applyDeviceRegistration(req)
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, ErrSubscription
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("Сервер подписки вернул HTTP %d. Проверьте срок действия, разрешённые клиенты и лимит устройств", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscription+1))
	if len(body) > maxSubscription { return "", nil, ErrCatalogBodyLimit }
	if err != nil { return "", nil, ErrSubscription }
	return string(body), resp.Header.Clone(), nil
}

// Only allow same-origin HTTPS redirects. Do not forward a subscription token via Referer.
func checkSubscriptionRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= 5 || !strings.EqualFold(req.URL.Scheme, "https") ||
		!strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		return ErrSubscription
	}
	if _, err := InspectLink(req.URL.String()); err != nil { return ErrSubscription }
	req.Header.Del("Referer")
	return nil
}

func decodeSubscriptionBody(body string) (string, error) {
	if len(body) > maxSubscription { return "", ErrSubscription }
	body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body), "\uFEFF"))
	if clashCandidate(body) || strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") || strings.Contains(body, "://") {
		return body, nil
	}
	body = strings.Map(func(r rune) rune { if unicode.IsSpace(r) { return -1 }; return r }, body)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(body); err == nil {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "\uFEFF")), nil
		}
	}
	return "", ErrSubscription
}

// parseLineSubscription preserves usable entries without treating unknown entries as routes.
func parseLineSubscription(body string) ([]string, int, error) {
	if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") { return nil, 0, ErrXrayJSON }
	var lines []string
	skipped, total := 0, 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") { continue }
		total++
		if total > 1000 { return nil, 0, ErrCatalogRowLimit }
		normalized, err := NormalizeImport(line)
		if err != nil { skipped++; continue }
		d, err := InspectLink(normalized)
		if err != nil || d.Kind != "single-node" { skipped++; continue }
		lines = append(lines, normalized)
	}
	if len(lines) == 0 { return nil, skipped, ErrSubscription }
	return lines, skipped, nil
}

func subscriptionLines(body string) ([]string, error) {
	decoded, err := decodeSubscriptionBody(body)
	if err != nil { return nil, err }
	lines, _, err := parseLineSubscription(decoded)
	return lines, err
}

// JSON is inspected only. Never run provider-supplied inbounds, routing, DNS or processes.
func inspectJSON(body string) (map[string]int, error) {
	type config struct { Outbounds []struct { Protocol string `json:"protocol"` } `json:"outbounds"` }
	var configs []config
	if strings.HasPrefix(body, "[") {
		if json.Unmarshal([]byte(body), &configs) != nil { return nil, ErrSubscription }
	} else {
		var c config
		if json.Unmarshal([]byte(body), &c) != nil { return nil, ErrSubscription }
		configs = []config{c}
	}
	if len(configs) > 1000 { return nil, ErrSubscription }
	counts := map[string]int{}
	for _, c := range configs {
		if len(c.Outbounds) > 1000 { return nil, ErrSubscription }
		for _, o := range c.Outbounds {
			switch strings.ToLower(o.Protocol) {
			case "vless", "vmess", "trojan", "shadowsocks", "socks", "wireguard", "hysteria2":
				counts[strings.ToLower(o.Protocol)]++
			}
		}
	}
	if len(counts) == 0 { return nil, ErrSubscription }
	return counts, nil
}

func InspectSubscriptionBody(body string) (SubscriptionPreview, error) {
	decoded, err := decodeSubscriptionBody(body)
	if err != nil { return SubscriptionPreview{}, err }
	if clashCandidate(decoded) {
  lines,skipped,e:=ClashLinks(decoded);if e!=nil{return SubscriptionPreview{},e}
  counts:=map[string]int{};for _,line:=range lines{d,_:=InspectLink(line);counts[d.Protocol]++}
  return SubscriptionPreview{Format:"clash-yaml",Protocols:counts,Skipped:skipped},nil
 }
 if strings.HasPrefix(decoded, "{") || strings.HasPrefix(decoded, "[") {
		if lines, skipped, err := StructuredLinks(decoded); err == nil {
   counts:=map[string]int{}
   for _,line:=range lines{d,_:=InspectLink(line);counts[d.Protocol]++}
   format:="structured-json"
   return SubscriptionPreview{Format:format,Protocols:counts,Skipped:skipped},nil
  }
  counts, err := inspectJSON(decoded)
  return SubscriptionPreview{Format:"xray-json", Protocols:counts}, err
	}
	lines, skipped, err := parseLineSubscription(decoded)
	if err != nil { return SubscriptionPreview{}, err }
	counts := map[string]int{}
	for _, line := range lines {
		d, _ := InspectLink(line)
		counts[d.Protocol]++
	}
	return SubscriptionPreview{Format:"share-links", Protocols:counts, Skipped:skipped}, nil
}

func FetchDetails(ctx context.Context, link string) (SubscriptionPreview, error) {
	normalized, err := NormalizeImport(link)
	if err != nil { return SubscriptionPreview{}, err }
	d, err := InspectLink(normalized)
	if err != nil { return SubscriptionPreview{}, err }
	if d.Kind == "single-node" { return SubscriptionPreview{Format:"share-links", Protocols:map[string]int{d.Protocol:1}}, nil }
	body, headers, err := fetchSubscriptionResponse(ctx, normalized)
	if err != nil { return SubscriptionPreview{}, err }
	p, err := InspectSubscriptionBody(body)
	if err != nil { return SubscriptionPreview{}, err }
	// Accept numeric usage metadata only, never arbitrary provider text or URL.
	var fields []string
	for _, field := range strings.Split(headers.Get("subscription-userinfo"), ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(field), "=")
		if !ok || len(v) == 0 || len(v) > 20 || strings.IndexFunc(v, func(r rune) bool { return r < '0' || r > '9' }) >= 0 { continue }
		switch k { case "upload", "download", "total", "expire": fields = append(fields, k+"="+v) }
	}
	p.UserInfo = strings.Join(fields, "; ")
	v := strings.TrimSpace(headers.Get("profile-update-interval"))
	if len(v) > 0 && len(v) <= 6 && strings.IndexFunc(v, func(r rune) bool { return r < '0' || r > '9' }) < 0 { p.UpdateInterval = v }
	return p, nil
}

func PreviewSubscription(body string) (map[string]int, error) {
	lines, err := subscriptionLines(body)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, line := range lines {
		d, _ := InspectLink(line)
		counts[d.Protocol]++
	}
	return counts, nil
}
func SubscriptionNodes(ctx context.Context, link string) ([]string, error) {
	body, err := fetchSubscription(ctx, link)
	if err != nil {
		return nil, err
	}
	return subscriptionLines(body)
}
