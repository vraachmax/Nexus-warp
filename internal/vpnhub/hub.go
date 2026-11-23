// Package vpnhub provides an offline import inspector and a fail-closed node selector.
// It does not download subscriptions, authenticate nodes, change routing or start a VPN.
package vpnhub

import (
	"errors"
	"math"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var (
	ErrInvalidLink       = errors.New("invalid or unsupported VPN link")
	ErrEncryptedHapp     = errors.New("Зашифрованную подписку откройте в Happ, затем подключите AI-пространство через его локальный SOCKS5")
	ErrNoEligible        = errors.New("no fully verified VPN node is eligible; keep VM network blocked")
	ErrPinnedUnavailable = errors.New("pinned VPN node unavailable or unverified; keep VM network blocked")
)

type ImportDescriptor struct {
	Kind     string // subscription or single-node
	Protocol string // static allowlisted label, no secrets
	Verified bool   // always false before live validation
}

// InspectLink is offline and returns no credentials, URLs or tokens.
// HTTPS inspection alone never authorizes fetching: the future dialer must
// revalidate EVERY DNS-resolved address and redirect to prevent SSRF/rebinding.
func InspectLink(input string) (ImportDescriptor, error) {
	s := strings.TrimSpace(input)
	if len(s) == 0 || len(s) > 16384 || strings.ContainsAny(s, "\x00\r\n\t") {
		return ImportDescriptor{}, ErrInvalidLink
	}
	lower := strings.ToLower(s)
	if IsHappEncrypted(s) || strings.HasPrefix(lower, "happ://crypto") {
		return ImportDescriptor{}, ErrEncryptedHapp
	}
	if strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(s)
		if err != nil || !u.IsAbs() || u.User != nil || u.Fragment != "" || u.Opaque != "" {
			return ImportDescriptor{}, ErrInvalidLink
		}
		host := strings.ToLower(u.Hostname())
		if host == "" || strings.ContainsAny(host, "%/\\ ") || strings.HasSuffix(host, ".") ||
			host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
			strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".test") || strings.HasSuffix(host, ".invalid") ||
			strings.HasSuffix(host, ".home.arpa") {
			return ImportDescriptor{}, ErrInvalidLink
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				return ImportDescriptor{}, ErrInvalidLink
			}
		} else {
			for _, ch := range host {
				if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '.') {
					return ImportDescriptor{}, ErrInvalidLink
				}
			}
		}
		if p := u.Port(); p != "" {
			port, err := strconv.Atoi(p)
			if err != nil || port < 1 || port > 65535 {
				return ImportDescriptor{}, ErrInvalidLink
			}
		}
		return ImportDescriptor{Kind: "subscription", Protocol: "https", Verified: false}, nil
	}
	scheme, payload, ok := strings.Cut(s, "://")
	if !ok || len(payload) < 4 || len(payload) > 16000 {
		return ImportDescriptor{}, ErrInvalidLink
	}
	switch strings.ToLower(scheme) {
	case "vless", "vmess", "trojan", "ss", "socks", "socks5", "hysteria2", "hy2":
		return ImportDescriptor{Kind: "single-node", Protocol: strings.ToLower(scheme), Verified: false}, nil
	}
	return ImportDescriptor{}, ErrInvalidLink
}

// Evidence is produced ONLY by a separate trusted network-gateway verifier.
// All bools default false; missing or unknown security evidence blocks the node.
type Evidence struct {
	ProviderApproved       bool
	TransportAuthenticated bool
	DenyByDefaultEnforced  bool
	GuestEgressVerified    bool
	DNSContained           bool
	IPv6Contained          bool
	KillSwitchVerified     bool
}

type Node struct {
	ID            string // stable provider/node identifier; never the raw subscription URL
	Country       string
	LatencyMs     int
	JitterMs      int
	PacketLossPct float64
	SuccessPct    float64
	Evidence      Evidence
}

func eligible(n Node, country string) bool {
	e := n.Evidence
	if n.ID == "" || len(n.ID) > 128 || !e.ProviderApproved || !e.TransportAuthenticated ||
		!e.DenyByDefaultEnforced || !e.GuestEgressVerified || !e.DNSContained ||
		!e.IPv6Contained || !e.KillSwitchVerified {
		return false
	}
	if country != "" && !strings.EqualFold(n.Country, country) {
		return false
	}
	if n.LatencyMs < 0 || n.LatencyMs > 5000 || n.JitterMs < 0 || n.JitterMs > 5000 ||
		math.IsNaN(n.PacketLossPct) || math.IsNaN(n.SuccessPct) ||
		math.IsInf(n.PacketLossPct, 0) || math.IsInf(n.SuccessPct, 0) ||
		n.PacketLossPct < 0 || n.PacketLossPct > 100 || n.SuccessPct < 95 || n.SuccessPct > 100 {
		return false
	}
	return true
}

func quality(n Node) float64 {
	latency := 100 / (1 + float64(n.LatencyMs)/80)
	jitter := 100 / (1 + float64(n.JitterMs)/20)
	return 0.45*n.SuccessPct + 0.30*latency + 0.15*jitter + 0.10*(100-n.PacketLossPct)
}

// SelectInitial returns a recommendation only; callers still require explicit
// user approval before saving a pin or allowing guest network traffic.
func SelectInitial(nodes []Node, country string) (Node, error) {
	seen := make(map[string]struct{}, len(nodes))
	var best Node
	bestSet := false
	for _, n := range nodes {
		if _, exists := seen[n.ID]; exists {
			return Node{}, ErrNoEligible
		}
		seen[n.ID] = struct{}{}
		if !eligible(n, country) {
			continue
		}
		if !bestSet || quality(n) > quality(best)+1e-9 || (math.Abs(quality(n)-quality(best)) < 1e-9 && n.ID < best.ID) {
			best = n
			bestSet = true
		}
	}
	if !bestSet {
		return Node{}, ErrNoEligible
	}
	return best, nil
}

// ResolvePinned is strict: it NEVER substitutes a different node, even if
// a faster or healthier node is available in the subscription.
func ResolvePinned(nodes []Node, pinnedID, country string) (Node, error) {
	if pinnedID == "" {
		return Node{}, ErrPinnedUnavailable
	}
	found := false
	var match Node
	for _, n := range nodes {
		if n.ID != pinnedID {
			continue
		}
		if found {
			return Node{}, ErrPinnedUnavailable
		} // ambiguous identity
		found = true
		match = n
	}
	if !found || !eligible(match, country) {
		return Node{}, ErrPinnedUnavailable
	}
	return match, nil
}
