package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"nexus-connect/internal/vpnhub"
)

// Both modes use the same canonical parser and IDs. Import never starts
// a tunnel, modifies system routes, changes the AI pin or creates a VM.
func loadNodeCatalog(ctx context.Context, root, link string, deviceID bool) (string, map[string]map[string]any, []map[string]string, int, error) {
	normalized, err := vpnhub.NormalizeImport(link)
	if err != nil { return "", nil, nil, 0, err }
	if vpnhub.IsHappEncrypted(normalized) { return "", nil, nil, 0, vpnhub.ErrEncryptedHapp }
	descriptor, err := vpnhub.InspectLink(normalized)
	if err != nil { return "", nil, nil, 0, err }
	lines := []string{normalized}
	if descriptor.Kind == "subscription" {
		if deviceID {
			ctx, err = vpnhub.WithDeviceRegistration(ctx, root, normalized)
			if err != nil { return "", nil, nil, 0, err }
		}
		lines, err = vpnhub.SubscriptionNodes(ctx, normalized)
		if err != nil { return "", nil, nil, 0, err }
	}
	nodes, choices, skipped := catalogNodes(lines)
	if len(nodes) == 0 { return "", nil, nil, skipped, errors.New("Нет поддерживаемых сетевым движком узлов") }
	return normalized, nodes, choices, skipped, nil
}

func catalogNodes(lines []string) (map[string]map[string]any, []map[string]string, int) {
	nodes := make(map[string]map[string]any)
	choices := []map[string]string{}
	skipped := 0
	for _, line := range lines {
		n, err := desktopNode(line)
		if err != nil { skipped++; continue }
		raw, err := json.Marshal(n)
		if err != nil { skipped++; continue }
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
		choices = append(choices, map[string]string{"id":id, "label":label, "protocol":fmt.Sprint(n["type"])})
	}
	return nodes, choices, skipped
}

// Native VPN Hub has its own IPC entry point. No guest state or user profile
// is modified; this first stage imports a catalog for the current UI session.
// Secrets and canonical engine configuration are not returned over IPC.
func (a *api) vpnCatalog(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") { return }
	var body struct { Action, Link string; Consent, DeviceID bool }
	if err := decode(w, r, &body); err != nil { fail(w,400,err); return }
	if body.Action != "import" || !body.Consent {
		fail(w,400,errors.New("Подтвердите импорт подписки")); return
	}
	if strings.TrimSpace(body.Link) == "" {
		fail(w,400,errors.New("Введите ссылку VPN-провайдера")); return
	}
	_, _, choices, skipped, err := loadNodeCatalog(r.Context(),a.service.Root,body.Link,body.DeviceID)
	if err != nil { fail(w,400,err); return }
	send(w,200,map[string]any{"nodes":choices,"skippedByEngine":skipped,"connected":false})
}
