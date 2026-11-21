package wg

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var validName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)
var validHost = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$`)

func ValidName(name string) bool { return validName.MatchString(name) }

func KeyPair() (private, public string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	// WireGuard-compatible private key clamping (same as wg genkey).
	raw[0] &= 248
	raw[31] &= 127
	raw[31] |= 64
	k, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

func checkKey(s string) error {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return errors.New("ключ WireGuard должен содержать 32 байта в base64")
	}
	return nil
}

func checkIPList(s string, prefixes bool) error {
	if s == "" {
		return errors.New("пустой список адресов")
	}
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if prefixes {
			if _, err := netip.ParsePrefix(item); err != nil {
				return fmt.Errorf("некорректная сеть %q", item)
			}
		} else {
			if _, err := netip.ParseAddr(item); err != nil {
				return fmt.Errorf("некорректный IP %q", item)
			}
		}
	}
	return nil
}

func CheckHost(host string) error {
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}
	if !validHost.MatchString(host) || strings.Contains(host, "..") {
		return errors.New("неверный адрес сервера")
	}
	return nil
}

func checkEndpoint(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return errors.New("Endpoint должен иметь вид host:port")
	}
	if err := CheckHost(host); err != nil {
		return err
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("неверный порт")
	}
	return nil
}

// NormalizeClient validates an imported config and rebuilds it from a strict allowlist.
// In particular shell-capable wg-quick directives (PreUp, PostUp, etc.) are rejected.
func NormalizeClient(input string) (string, error) {
	if len(input) > 16384 {
		return "", errors.New("конфигурация слишком большая")
	}
	section := ""
	sections := map[string]map[string]string{"Interface": {}, "Peer": {}}
	counts := map[string]int{}
	allowed := map[string]map[string]bool{
		"Interface": {"PrivateKey": true, "Address": true, "DNS": true, "MTU": true},
		"Peer":      {"PublicKey": true, "PresharedKey": true, "Endpoint": true, "AllowedIPs": true, "PersistentKeepalive": true},
	}
	for no, raw := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if line != "[Interface]" && line != "[Peer]" {
				return "", fmt.Errorf("строка %d: неизвестная секция", no+1)
			}
			section = strings.Trim(line, "[]")
			counts[section]++
			if counts[section] > 1 {
				return "", errors.New("MVP поддерживает один интерфейс и одного peer")
			}
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !ok || !allowed[section][key] || val == "" {
			return "", fmt.Errorf("строка %d: запрещённая или некорректная директива %q", no+1, key)
		}
		if _, exists := sections[section][key]; exists {
			return "", fmt.Errorf("повтор ключа %s", key)
		}
		sections[section][key] = val
	}
	a, b := sections["Interface"], sections["Peer"]
	for _, k := range []string{"PrivateKey", "Address"} {
		if a[k] == "" {
			return "", fmt.Errorf("отсутствует Interface.%s", k)
		}
	}
	for _, k := range []string{"PublicKey", "Endpoint", "AllowedIPs"} {
		if b[k] == "" {
			return "", fmt.Errorf("отсутствует Peer.%s", k)
		}
	}
	for _, k := range []string{"PrivateKey"} {
		if err := checkKey(a[k]); err != nil {
			return "", err
		}
	}
	for _, k := range []string{"PublicKey", "PresharedKey"} {
		if b[k] != "" {
			if err := checkKey(b[k]); err != nil {
				return "", err
			}
		}
	}
	if err := checkIPList(a["Address"], true); err != nil {
		return "", err
	}
	if a["DNS"] != "" {
		if err := checkIPList(a["DNS"], false); err != nil {
			return "", err
		}
	}
	if err := checkIPList(b["AllowedIPs"], true); err != nil {
		return "", err
	}
	if err := checkEndpoint(b["Endpoint"]); err != nil {
		return "", err
	}
	if a["MTU"] != "" {
		m, e := strconv.Atoi(a["MTU"])
		if e != nil || m < 576 || m > 9000 {
			return "", errors.New("MTU должен быть от 576 до 9000")
		}
	}
	if b["PersistentKeepalive"] != "" {
		p, e := strconv.Atoi(b["PersistentKeepalive"])
		if e != nil || p < 0 || p > 65535 {
			return "", errors.New("неверный PersistentKeepalive")
		}
	}
	var out strings.Builder
	out.WriteString("[Interface]\n")
	for _, k := range []string{"PrivateKey", "Address", "DNS", "MTU"} {
		if a[k] != "" {
			fmt.Fprintf(&out, "%s = %s\n", k, a[k])
		}
	}
	out.WriteString("\n[Peer]\n")
	for _, k := range []string{"PublicKey", "PresharedKey", "Endpoint", "AllowedIPs", "PersistentKeepalive"} {
		if b[k] != "" {
			fmt.Fprintf(&out, "%s = %s\n", k, b[k])
		}
	}
	return out.String(), nil
}

// GeneratePair builds one IPv4 WireGuard server/client pair using a fixed private subnet.
// There is no server firewall/NAT automation in this function.
func GeneratePair(host string, port int) (server, client string, err error) {
	if err = CheckHost(host); err != nil {
		return
	}
	if port < 1 || port > 65535 {
		err = errors.New("порт должен быть 1–65535")
		return
	}
	sk, sp, e := KeyPair()
	if e != nil {
		err = e
		return
	}
	ck, cp, e := KeyPair()
	if e != nil {
		err = e
		return
	}
	server = fmt.Sprintf("[Interface]\nAddress = 10.77.0.1/24\nListenPort = %d\nPrivateKey = %s\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 10.77.0.2/32\n", port, sk, cp)
	client = fmt.Sprintf("[Interface]\nAddress = 10.77.0.2/32\nPrivateKey = %s\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = %s\nEndpoint = %s\nAllowedIPs = 0.0.0.0/0, ::/0\nPersistentKeepalive = 25\n", ck, sp, net.JoinHostPort(host, strconv.Itoa(port)))
	return
}
