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
