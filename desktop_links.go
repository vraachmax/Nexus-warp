package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func decodeNodeBase64(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		b, e := enc.DecodeString(s)
		if e == nil {
			return b, nil
		}
	}
	return nil, errors.New("Неверный формат узла")
}
func vmessNode(line string) (map[string]any, error) {
	raw, err := decodeNodeBase64(strings.TrimPrefix(strings.SplitN(line, "#", 2)[0], "vmess://"))
	if err != nil {
		return nil, err
	}
	var share struct {
		Add, ID, Net, TLS, SNI, Host, Path, Scy, Type string
		Port, Aid                                     json.RawMessage
	}
	if json.Unmarshal(raw, &share) != nil || share.Add == "" || share.ID == "" || share.TLS != "tls" || (share.Net != "ws" && share.Net != "tcp") || (share.Type != "" && share.Type != "none") {
		return nil, errors.New("Требуется VMess TLS с TCP или WebSocket")
	}
	port, err := strconv.Atoi(strings.Trim(string(share.Port), "\""))
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("Неверный порт VMess")
	}
	aid := 0
	if len(share.Aid) > 0 {
		aid, err = strconv.Atoi(strings.Trim(string(share.Aid), "\""))
		if err != nil || aid < 0 {
			return nil, errors.New("Неверный alterId")
		}
	}
	cipher := share.Scy
	if cipher == "" {
		cipher = "auto"
	}
	n := map[string]any{"name": "Nexus tunnel", "type": "vmess", "server": share.Add, "port": port, "uuid": share.ID, "alterId": aid, "cipher": cipher, "tls": true, "skip-cert-verify": false, "network": share.Net}
	if share.SNI != "" {
		n["servername"] = share.SNI
	}
	if share.Net == "ws" {
		n["ws-opts"] = map[string]any{"path": share.Path, "headers": map[string]string{"Host": share.Host}}
	}
	return n, nil
}
func shadowsocksNode(line string) (map[string]any, error) {
	u, err := url.Parse(line)
	bad := errors.New("Требуется ссылка Shadowsocks SIP002 без плагина")
	if err != nil || u.User == nil || u.RawQuery != "" {
		return nil, bad
	}
	host, portText, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		return nil, bad
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, bad
	}
	cipher := u.User.Username()
	password, ok := u.User.Password()
	if !ok {
		decoded, err := decodeNodeBase64(cipher)
		if err != nil {
			return nil, bad
		}
		cipher, password, ok = strings.Cut(string(decoded), ":")
	}
	if !ok || password == "" {
		return nil, bad
	}
	switch cipher {
	case "aes-128-gcm", "aes-192-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
	default:
		return nil, bad
	}
	return map[string]any{"name": "Nexus tunnel", "type": "ss", "server": host, "port": port, "cipher": cipher, "password": password}, nil
}

func socksNode(line string) (map[string]any, error) {
	bad := errors.New("Проверьте адрес и порт SOCKS5")
	_, rest, _ := strings.Cut(line, "://")
	rest = strings.SplitN(rest, "#", 2)[0]
	if !strings.Contains(rest, ":") && !strings.Contains(rest, "@") {
		raw, e := decodeNodeBase64(rest)
		if e != nil {
			return nil, bad
		}
		rest = string(raw)
	}
	u, e := url.Parse("socks5://" + rest)
	if e != nil || u.Hostname() == "" || u.RawQuery != "" || u.Path != "" {
		return nil, bad
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return nil, bad
	}
	n := map[string]any{"name": "Nexus tunnel", "type": "socks5", "server": u.Hostname(), "port": port}
	if u.User != nil {
		name := u.User.Username()
		pass, ok := u.User.Password()
		if !ok {
			raw, e := decodeNodeBase64(name)
			if e != nil {
				return nil, bad
			}
			name, pass, ok = strings.Cut(string(raw), ":")
		}
		if !ok || name == "" {
			return nil, bad
		}
		n["username"] = name
		n["password"] = pass
	}
	return n, nil
}
func hysteriaNode(line string) (map[string]any, error) {
	bad := errors.New("Неподдерживаемые параметры Hysteria2")
	u, e := url.Parse(line)
	if e != nil || u.Hostname() == "" {
		return nil, bad
	}
	port := 443
	if u.Port() != "" {
		port, e = strconv.Atoi(u.Port())
		if e != nil || port < 1 || port > 65535 {
			return nil, bad
		}
	}
	q := u.Query()
	for k := range q {
		switch k {
		case "auth", "sni", "obfs", "obfs-password", "insecure":
		default:
			return nil, bad
		}
	}
	if q.Get("insecure") != "" && q.Get("insecure") != "0" && q.Get("insecure") != "false" {
		return nil, bad
	}
	auth := q.Get("auth")
	if u.User != nil {
		auth = u.User.Username()
		if pass, ok := u.User.Password(); ok {
			auth += ":" + pass
		}
	}
	if auth == "" {
		return nil, bad
	}
	n := map[string]any{"name": "Nexus tunnel", "type": "hysteria2", "server": u.Hostname(), "port": port, "password": auth, "skip-cert-verify": false}
	if s := q.Get("sni"); s != "" {
		n["sni"] = s
	}
	if obfs := q.Get("obfs"); obfs != "" {
		if obfs != "salamander" || q.Get("obfs-password") == "" {
			return nil, bad
		}
		n["obfs"] = obfs
		n["obfs-password"] = q.Get("obfs-password")
	}
	return n, nil
}
