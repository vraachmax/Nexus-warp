package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"nexus-connect/internal/vpnhub"
)

// Probe through the very same upstream as the guest. No direct transport fallback.
func observeExit(ctx context.Context, upstream string) (string, error) {
	proxy := &url.URL{Scheme: "http", Host: upstream}
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.ipify.org", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("Проверка выхода через узел недоступна")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 80))
	if err != nil {
		return "", err
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(data)))
	if resp.StatusCode != 200 || err != nil || !vpnhub.PublicAddress(ip) {
		return "", errors.New("Не удалось подтвердить внешний IP узла")
	}
	return ip.Unmap().String(), nil
}
func verifyExit(path, observed string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return writeSubscription(path, []byte(observed))
	}
	if err != nil {
		return err
	}
	if string(data) != observed {
		return errors.New("Внешний IP изменился. Доступ пространства заблокирован")
	}
	return nil
}
func serveGuest(listener net.Listener, upstream string) {
	defer listener.Close()
	for {
		guest, err := listener.Accept()
		if err != nil {
			return
		}
		if guest.RemoteAddr().(*net.TCPAddr).IP.String() != "192.168.231.2" {
			guest.Close()
			continue
		}
		go func(client net.Conn) {
			defer client.Close()
			remote, err := net.DialTimeout("tcp4", upstream, 3*time.Second)
			if err != nil {
				return
			}
			defer remote.Close()
			go func() { _, _ = io.Copy(remote, client); remote.(*net.TCPConn).CloseWrite() }()
			_, _ = io.Copy(client, remote)
		}(guest)
	}
}
