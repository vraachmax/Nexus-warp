package vpnhub

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var ErrSubscription = errors.New("подписка недоступна или содержит неподдерживаемые данные")

var ErrDeviceRequired = errors.New("Провайдер отклонил идентификацию устройства. Проверьте привязку и лимит устройств в подписке.")

const maxSubscription = 1 << 20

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
func FetchPreview(ctx context.Context, link string, deviceRoot string) (map[string]int, error) {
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
	body, err := fetchSubscription(ctx, normalized, deviceRoot)
	if err != nil {
		return nil, err
	}
	return PreviewSubscription(body)
}

func fetchSubscription(ctx context.Context, link, deviceRoot string) (string, error) {
	d, err := InspectLink(link)
	if err != nil || d.Kind != "subscription" {
		return "", ErrSubscription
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
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(addresses[0].String(), port))
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return ErrSubscription }}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSpace(link), nil)
	if err != nil {
		return "", ErrSubscription
	}
	if deviceRoot != "" {
		id, e := deviceID(deviceRoot, link)
		if e != nil {
			return "", e
		}
		req.Header.Set("X-Hwid", id)
	}
	req.Header.Set("User-Agent", "NEXUS-Subscription-Preview/0.6")
	resp, err := client.Do(req)
	if err != nil {
		return "", ErrSubscription
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ErrSubscription
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscription+1))
	if err != nil || len(body) > maxSubscription {
		return "", ErrSubscription
	}
	return string(body), nil
}

func subscriptionLines(body string) ([]string, error) {
	if len(body) > maxSubscription {
		return nil, ErrSubscription
	}
	body = strings.TrimSpace(body)
	if !strings.Contains(body, "://") {
		var decoded []byte
		var err error
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			decoded, err = encoding.DecodeString(body)
			if err == nil {
				break
			}
		}
		if err != nil {
			return nil, ErrSubscription
		}
		body = string(decoded)
	}
	var lines []string
	total := 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		d, err := InspectLink(line)
		if err != nil || d.Kind != "single-node" {
			return nil, ErrSubscription
		}
		u, _ := url.Parse(line)
		if u != nil && strings.Contains(strings.ToLower(u.Fragment), "hwid") {
			if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !PublicAddress(addr) {
				return nil, ErrDeviceRequired
			}
		}
		total++
		if total > 1000 {
			return nil, ErrSubscription
		}
		lines = append(lines, line)
	}
	if total == 0 {
		return nil, ErrSubscription
	}
	return lines, nil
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
func SubscriptionNodes(ctx context.Context, link, deviceRoot string) ([]string, error) {
	body, err := fetchSubscription(ctx, link, deviceRoot)
	if err != nil {
		return nil, err
	}
	return subscriptionLines(body)
}
