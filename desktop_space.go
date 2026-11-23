package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"nexus-connect/internal/vpnhub"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed desktop/space.ps1
var desktopBootstrap string

var desktopLock sync.Mutex
var gatewayProcess *exec.Cmd
var gatewayDone chan struct{}

// Parse only transports we implement. Unsupported nodes never become direct routes.
func desktopNode(line string) (map[string]any, error) {
	unavailable := errors.New("В подписке требуется VLESS или Trojan с TLS/Reality, TCP или WebSocket")
	u, e := url.Parse(line)
	if e != nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" || (u.Scheme != "vless" && u.Scheme != "trojan") {
		return nil, unavailable
	}
	q := u.Query()
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return nil, unavailable
	}
	transport := q.Get("type")
	if transport == "" {
		transport = "tcp"
	}
	if transport != "tcp" && transport != "ws" {
		return nil, unavailable
	}
	security := q.Get("security")
	if security != "tls" && !(u.Scheme == "trojan" && security == "") && !(security == "reality" && u.Scheme == "vless") {
		return nil, unavailable
	}
	n := map[string]any{"name": "Nexus tunnel", "type": u.Scheme, "server": u.Hostname(), "port": port, "network": transport, "tls": true, "skip-cert-verify": false}
	if u.Scheme == "trojan" {
		n["password"] = u.User.Username()
		if q.Get("sni") != "" {
			n["sni"] = q.Get("sni")
		}
	} else {
		n["uuid"] = u.User.Username()
		if q.Get("sni") != "" {
			n["servername"] = q.Get("sni")
		}
		if flow := q.Get("flow"); flow != "" {
			n["flow"] = flow
		}
	}
	if fp := q.Get("fp"); fp != "" {
		n["client-fingerprint"] = fp
	}
	if security == "reality" {
		if q.Get("pbk") == "" || q.Get("sni") == "" {
			return nil, unavailable
		}
		n["reality-opts"] = map[string]string{"public-key": q.Get("pbk"), "short-id": q.Get("sid")}
		if q.Get("fp") == "" {
			n["client-fingerprint"] = "chrome"
		}
	}
	if transport == "ws" {
		n["ws-opts"] = map[string]any{"path": q.Get("path"), "headers": map[string]string{"Host": q.Get("host")}}
	}
	return n, nil
}
func gatewayConfig(n map[string]any) []byte {
	data, _ := json.Marshal(map[string]any{"port": 7898, "allow-lan": true, "bind-address": "192.168.231.1", "lan-allowed-ips": []string{"192.168.231.2/32"}, "mode": "rule", "log-level": "silent", "ipv6": false, "proxies": []any{n}, "rules": []string{"MATCH,Nexus tunnel"}})
	return data
}
func launchDesktop(ctx context.Context, root, image string, node map[string]any) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	folder := filepath.Dir(exe)
	core := filepath.Join(folder, "mihomo.exe")
	f, err := os.Open(core)
	if err != nil {
		return errors.New("Распакуйте весь архив NEXUS вместе с mihomo.exe")
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil || hex.EncodeToString(h.Sum(nil)) != "5a0231811a80b27477ebdee15684b41946d01afbd2114534e9a4b256125ca147" {
		return errors.New("Контрольная сумма сетевого движка не совпадает")
	}
	iso := filepath.Join(folder, "NexusSetup.iso")
	if _, err = os.Stat(iso); err != nil {
		return errors.New("В каталоге приложения отсутствует NexusSetup.iso")
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(root, "session-")
	if err != nil {
		return err
	}
	owned := true
	defer func() {
		if owned {
			os.RemoveAll(temp)
		}
	}()
	config := filepath.Join(temp, "config.yaml")
	if err = os.WriteFile(config, gatewayConfig(node), 0600); err != nil {
		return err
	}
	check := exec.CommandContext(ctx, core, "-t", "-d", temp, "-f", config)
	if check.Run() != nil {
		return errors.New("Сетевой движок отклонил профиль")
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	bootstrap := filepath.Join(temp, "space.ps1")
	if err = os.WriteFile(bootstrap, []byte(desktopBootstrap), 0600); err != nil {
		return err
	}
	setup := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", bootstrap)
	setup.Env = append(os.Environ(), "NEXUS_VM_ROOT="+root, "NEXUS_BASE_IMAGE="+image, "NEXUS_SETUP_ISO="+iso)
	if output, e := setup.CombinedOutput(); e != nil {
		return fmt.Errorf("Hyper-V: %s", strings.TrimSpace(string(output)))
	}
	if gatewayProcess != nil {
		_ = gatewayProcess.Process.Kill()
		<-gatewayDone
		gatewayProcess = nil
	}
	addr := "192.168.231.1:7898"
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return errors.New("Адрес шлюза занят или недоступен")
	}
	listener.Close()
	cmd := exec.Command(core, "-d", temp, "-f", config)
	if err = cmd.Start(); err != nil {
		return err
	}
	release, err := bindGateway(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	done := make(chan struct{})
	gatewayDone = done
	gatewayProcess = cmd
	owned = false
	go func() {
		_ = cmd.Wait()
		release()
		os.RemoveAll(temp)
		close(done)
		desktopLock.Lock()
		if gatewayProcess == cmd {
			gatewayProcess = nil
		}
		desktopLock.Unlock()
	}()
	for i := 0; i < 50; i++ {
		conn, e := net.DialTimeout("tcp4", addr, 100*time.Millisecond)
		if e == nil {
			conn.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return errors.New("Шлюз не открыл порт гостевой сети")
}
func (a *api) desktopSpace(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Link, Image, Action, NodeID, PreviousID string
		Consent                                 bool
	}
	if e := decode(w, r, &body); e != nil {
		fail(w, 400, e)
		return
	}
	if runtime.GOOS != "windows" {
		fail(w, 400, errors.New("Постоянное пространство требует Windows с Hyper-V"))
		return
	}
	if !desktopLock.TryLock() {
		fail(w, 409, errors.New("Операция уже выполняется"))
		return
	}
	defer desktopLock.Unlock()
	if body.Action == "stop" {
		if gatewayProcess != nil {
			if e := gatewayProcess.Process.Kill(); e != nil {
				fail(w, 500, e)
				return
			}
		}
		if gatewayProcess != nil {
			<-gatewayDone
			gatewayProcess = nil
		}
		send(w, 200, map[string]string{"message": "Шлюз остановлен. Диск пространства сохранён."})
		return
	}
	if (body.Action != "open" && body.Action != "nodes") || !body.Consent {
		fail(w, 400, errors.New("Подтвердите подключение к провайдеру"))
		return
	}
	lines := []string{body.Link}
	if strings.HasPrefix(body.Link, "https://") {
		var e error
		lines, e = vpnhub.SubscriptionNodes(r.Context(), body.Link)
		if e != nil {
			fail(w, 400, e)
			return
		}
	}
	pinPath := filepath.Join(a.service.Root, "ai-node.id")
	saved, err := os.ReadFile(pinPath)
	if err != nil && !os.IsNotExist(err) {
		fail(w, 500, err)
		return
	}
	nodes := make(map[string]map[string]any)
	choices := []map[string]string{}
	for _, line := range lines {
		n, e := desktopNode(line)
		if e != nil {
			continue
		}
		raw, _ := json.Marshal(n)
		id := fmt.Sprintf("%x", sha256.Sum256(raw))
		if nodes[id] != nil {
			continue
		}
		nodes[id] = n
		u, _ := url.Parse(line)
		label := u.Host
		if u.Fragment != "" {
			label = u.Fragment + " · " + label
		}
		choices = append(choices, map[string]string{"id": id, "label": label})
	}
	if len(nodes) == 0 {
		fail(w, 400, errors.New("Нет поддерживаемых узлов"))
		return
	}
	if body.Action == "nodes" {
		send(w, 200, map[string]any{"nodes": choices, "saved": string(saved)})
		return
	}
	id := body.NodeID
	if id == "" {
		id = string(saved)
	}
	node := nodes[id]
	if node == nil {
		fail(w, 409, errors.New("Выберите сервер вручную. Автоматическая замена отключена."))
		return
	}
	if id != string(saved) {
		if body.PreviousID != string(saved) {
			fail(w, 409, errors.New("Закреплённый узел изменился. Обновите список"))
			return
		}
		if gatewayProcess != nil {
			fail(w, 409, errors.New("Перед сменой узла отключите шлюз"))
			return
		}
		tmp, e := os.CreateTemp(a.service.Root, ".ai-node-*")
		if e != nil {
			fail(w, 500, e)
			return
		}
		defer os.Remove(tmp.Name())
		_, e = tmp.WriteString(id)
		closeErr := tmp.Close()
		if e == nil {
			e = closeErr
		}
		if e == nil {
			e = os.Rename(tmp.Name(), pinPath)
		}
		if e != nil {
			fail(w, 500, e)
			return
		}
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(45 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Minute)
	defer cancel()
	if err = launchDesktop(ctx, filepath.Join(a.service.Root, "desktop-vm"), body.Image, node); err != nil {
		fail(w, 400, err)
		return
	}
	send(w, 200, map[string]string{"message": "Окно Hyper-V открыто, локальный шлюз принимает соединения. Доступ к сервисам проверяется внутри гостя."})
}
