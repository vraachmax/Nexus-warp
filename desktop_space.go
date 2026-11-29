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

//go:embed desktop/backup.ps1
var desktopBackup string

//go:embed desktop/preflight.ps1
var preflightScript string

var desktopLock sync.Mutex
var gatewayProcess *exec.Cmd
var gatewayDone chan struct{}
var gatewayNotice string
var activeUpstream string
var hostVPN bool
var guestListener net.Listener

// Parse only transports we implement. Unsupported nodes never become direct routes.
func desktopNode(line string) (map[string]any, error) {
	if strings.HasPrefix(line, "socks://") || strings.HasPrefix(line, "socks5://") {
		return socksNode(line)
	}
	if strings.HasPrefix(line, "hy2://") || strings.HasPrefix(line, "hysteria2://") {
		return hysteriaNode(line)
	}
	if strings.HasPrefix(line, "vmess://") {
		return vmessNode(line)
	}
	if strings.HasPrefix(line, "ss://") {
		return shadowsocksNode(line)
	}
	unavailable := errors.New("В подписке требуется VLESS или Trojan с TLS/Reality, TCP или WebSocket")
	u, e := url.Parse(line)
	if e != nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" || (u.Scheme != "vless" && u.Scheme != "trojan") {
		return nil, unavailable
	}
	q := u.Query()
	if q.Has("fm") {
		return nil, unavailable
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return nil, unavailable
	}
	transport := q.Get("type")
	if transport == "" {
		transport = "tcp"
	}
	if transport != "tcp" && transport != "ws" && transport != "grpc" {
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
	if transport == "grpc" {
		if q.Get("serviceName") == "" || (q.Get("mode") != "" && q.Get("mode") != "gun") {
			return nil, unavailable
		}
		n["grpc-opts"] = map[string]string{"grpc-service-name": q.Get("serviceName")}
	}
	if alpn := q.Get("alpn"); alpn != "" {
		n["alpn"] = strings.Split(alpn, ",")
	}
	if transport == "ws" {
		n["ws-opts"] = map[string]any{"path": q.Get("path"), "headers": map[string]string{"Host": q.Get("host")}}
	}
	return n, nil
}
func gatewayConfig(n map[string]any, port int) []byte { return coreConfig(n, port, true) }
func coreConfig(n map[string]any, port int, systemVPN bool) []byte {
	data, _ := json.Marshal(map[string]any{
		"tun":  map[string]any{"enable": systemVPN, "device": "NexusVPN", "stack": "mixed", "auto-route": true, "auto-detect-interface": true, "strict-route": true, "dns-hijack": []string{"any:53", "tcp://any:53"}},
		"dns":  map[string]any{"enable": true, "ipv6": true, "enhanced-mode": "fake-ip", "nameserver": []string{"https://1.1.1.1/dns-query#Nexus tunnel"}, "proxy-server-nameserver": []string{"https://1.1.1.1/dns-query"}},
		"port": port, "allow-lan": false, "bind-address": "127.0.0.1", "mode": "rule", "log-level": "silent", "ipv6": true, "proxies": []any{n}, "rules": []string{"MATCH,Nexus tunnel"}})
	return data
}
func launchDesktop(ctx context.Context, root, image string, node map[string]any, lockExit, gatewayOnly bool) error {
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
	if _, err = os.Stat(iso); !gatewayOnly && err != nil {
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
	if !gatewayOnly {
		if err := openGuest(ctx, root, image, temp, iso); err != nil {
			return err
		}
		if gatewayProcess != nil {
			return attachGuest()
		}
	}
	// Hold an ephemeral port until the verified core is ready to start.
	portLease, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer portLease.Close()
	upstream := portLease.Addr().String()
	config := filepath.Join(temp, "config.yaml")
	if err = os.WriteFile(config, coreConfig(node, portLease.Addr().(*net.TCPAddr).Port, gatewayOnly), 0600); err != nil {
		return err
	}
	check := exec.CommandContext(ctx, core, "-t", "-d", temp, "-f", config)
	backgroundCommand(check)
	if check.Run() != nil {
		return errors.New("Сетевой движок отклонил профиль")
	}
	reattachGuest := guestListener != nil
	if gatewayProcess != nil {
		_ = gatewayProcess.Process.Kill()
		<-gatewayDone
		gatewayProcess = nil
		closeGuestListener()
	}
	portLease.Close()
	cmd := exec.Command(core, "-d", temp, "-f", config)
	backgroundCommand(cmd)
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
			closeGuestListener()
			gatewayProcess = nil
		}
		desktopLock.Unlock()
	}()
	for i := 0; i < 300; i++ {
		select {
		case <-done:
			return fmt.Errorf("Сетевой движок завершился при запуске (код %d)", cmd.ProcessState.ExitCode())
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return ctx.Err()
		default:
		}
		conn, e := net.DialTimeout("tcp4", upstream, 100*time.Millisecond)
		if e == nil {
			conn.Close()
			pin := filepath.Join(root, "exit-ip")
			ip, e := observeExit(ctx, upstream)
			if e != nil {
				_ = cmd.Process.Kill()
				return e
			}
			if lockExit {
				if e = verifyExit(pin, ip); e != nil {
					_ = cmd.Process.Kill()
					return e
				}
				go func() {
					ticker := time.NewTicker(30 * time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-done:
							return
						case <-ticker.C:
							value, e := observeExit(context.Background(), upstream)
							if e == nil && value == ip {
								continue
							}
							_ = cmd.Process.Kill()
							desktopLock.Lock()
							if gatewayProcess == cmd || gatewayProcess == nil {
								gatewayNotice = "Контроль внешнего IP остановил шлюз. Проверьте доступность закреплённого узла."
							}
							desktopLock.Unlock()
							return
						}
					}
				}()
			}
			if gatewayOnly {
				if err := verifyWindowsRoute(ctx); err != nil {
					_ = cmd.Process.Kill()
					return err
				}
			}
			hostVPN = gatewayOnly
			gatewayNotice = ""
			activeUpstream = upstream
			if !gatewayOnly || reattachGuest {
				if e := attachGuest(); e != nil {
					_ = cmd.Process.Kill()
					return e
				}
			}
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return errors.New("За 30 секунд движок не открыл локальный прокси. Проверьте, разрешён ли запуск mihomo.exe в Windows.")
}
func closeGuestListener() {
	if guestListener != nil {
		guestListener.Close()
		guestListener = nil
	}
	activeUpstream = ""
	hostVPN = false
}
func openGuest(ctx context.Context, root, image, temp, iso string) error {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	bootstrap := filepath.Join(temp, "space.ps1")
	if err := os.WriteFile(bootstrap, []byte(desktopBootstrap), 0600); err != nil {
		return err
	}
	setup := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", bootstrap)
	setup.Env = append(os.Environ(), "NEXUS_VM_ROOT="+root, "NEXUS_BASE_IMAGE="+image, "NEXUS_SETUP_ISO="+iso)
	backgroundCommand(setup)
	if output, e := setup.CombinedOutput(); e != nil {
		return fmt.Errorf("Hyper-V: %s", strings.TrimSpace(string(output)))
	}

	return nil
}
func attachGuest() error {
	if guestListener == nil {
		listener, e := net.Listen("tcp4", "192.168.231.1:7898")
		if e != nil {
			return errors.New("Адрес шлюза пространства недоступен")
		}
		guestListener = listener
		go serveGuest(listener, activeUpstream)
	}
	return nil
}
func (a *api) desktopSpace(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Link, Image, Action, NodeID, PreviousID, Backup string
		DeviceID, LockExit, Consent, Remember           bool
	}
	if e := decode(w, r, &body); e != nil {
		fail(w, 400, e)
		return
	}
	if runtime.GOOS != "windows" {
		fail(w, 400, errors.New("Постоянное пространство требует Windows с Hyper-V"))
		return
	}
	if body.Action == "preflight" || body.Action == "pick-image" {
		script := preflightScript
		if body.Action == "pick-image" {
			script = `[Console]::OutputEncoding=New-Object Text.UTF8Encoding($false);Add-Type -AssemblyName System.Windows.Forms;$f=New-Object Windows.Forms.OpenFileDialog;$f.Filter="Windows ISO or VHDX|*.iso;*.vhdx";if($f.ShowDialog() -eq 'OK'){[Console]::Write($f.FileName)}`
		}
		shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if body.Action == "pick-image" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
		}
		cmd := exec.CommandContext(r.Context(), shell, "-STA", "-NoProfile", "-Command", script)
		backgroundCommand(cmd)
		output, err := cmd.Output()
		if err != nil {
			fail(w, 500, errors.New("Не удалось получить сведения Windows"))
			return
		}
		if body.Action == "pick-image" {
			send(w, 200, map[string]string{"path": strings.TrimSpace(string(output))})
			return
		}
		var result map[string]any
		if json.Unmarshal(output, &result) != nil {
			fail(w, 500, errors.New("Не удалось прочитать результат проверки"))
			return
		}
		send(w, 200, result)
		return
	}
	if (body.Action == "open" || body.Action == "connect") && !networkAdmin() {
		fail(w, 400, errors.New("Nexus запущен с обычными правами. Закройте окно и выберите «Запуск от имени администратора»."))
		return
	}
	if !desktopLock.TryLock() {
		fail(w, 409, errors.New("Операция уже выполняется"))
		return
	}
	defer desktopLock.Unlock()
	vmRoot := filepath.Join(a.service.Root, "desktop-vm")
	exitPin := filepath.Join(vmRoot, "exit-ip")
	if body.Action == "diagnostics" {
		launchPrivacyCheck(w, r, a.service.Root)
		return
	}
	if body.Action == "probe" {
		if !body.Consent || gatewayProcess == nil {
			fail(w, 400, errors.New("Сначала подключите VPN"))
			return
		}
		start := time.Now()
		ip, e := observeExit(r.Context(), activeUpstream)
		if e != nil {
			fail(w, 400, e)
			return
		}
		send(w, 200, map[string]any{"ip": ip, "ms": time.Since(start).Milliseconds()})
		return
	}
	if body.Action == "state" {
		_, e := os.Stat(filepath.Join(a.service.Root, "subscription.dpapi"))
		pin, _ := os.ReadFile(exitPin)
		_, diskErr := os.Stat(filepath.Join(vmRoot, "Desktop.vhdx"))
		send(w, 200, map[string]any{"prepared": diskErr == nil, "connected": gatewayProcess != nil && hostVPN, "gateway": gatewayProcess != nil, "saved": e == nil, "ip": string(pin), "notice": gatewayNotice})
		return
	}
	if body.Action == "reset-exit" {
		if !body.Consent || gatewayProcess != nil {
			fail(w, 400, errors.New("Остановите шлюз и подтвердите сброс"))
			return
		}
		e := os.Remove(exitPin)
		if e != nil && !os.IsNotExist(e) {
			fail(w, 500, e)
			return
		}
		send(w, 200, map[string]string{"message": "Закрепление внешнего IP сброшено"})
		return
	}
	if body.Action == "backups" {
		paths, err := filepath.Glob(filepath.Join(vmRoot, "Backups", "*.vhdx"))
		if err != nil {
			fail(w, 500, err)
			return
		}
		names := []string{}
		for i := len(paths) - 1; i >= 0; i-- {
			names = append(names, filepath.Base(paths[i]))
		}
		send(w, 200, map[string]any{"names": names})
		return
	}
	if body.Action == "backup" || body.Action == "restore" {
		if body.Action == "restore" && !body.Consent {
			fail(w, 400, errors.New("Подтвердите восстановление"))
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Hour))
		cmd := exec.CommandContext(r.Context(), filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", desktopBackup)
		cmd.Env = append(os.Environ(), "NEXUS_VM_ROOT="+vmRoot, "NEXUS_DISK_ACTION="+body.Action, "NEXUS_BACKUP_NAME="+body.Backup)
		if output, err := cmd.CombinedOutput(); err != nil {
			fail(w, 400, fmt.Errorf("Hyper-V: %s", output))
			return
		}
		send(w, 200, map[string]string{"message": "Операция с копией завершена."})
		return
	}
	secretPath := filepath.Join(a.service.Root, "subscription.dpapi")
	if body.Action == "forget" {
		err := os.Remove(secretPath)
		if err != nil && !os.IsNotExist(err) {
			fail(w, 500, err)
			return
		}
		send(w, 200, map[string]string{"message": "Сохранённая ссылка удалена"})
		return
	}
	if body.Action == "stop" {
		if gatewayProcess != nil {
			if e := gatewayProcess.Process.Kill(); e != nil {
				fail(w, 500, e)
				return
			}
		}
		if gatewayProcess != nil {
			<-gatewayDone
			closeGuestListener()
			gatewayProcess = nil
		}
		send(w, 200, map[string]string{"message": "Шлюз остановлен. Диск пространства сохранён."})
		return
	}
	if (body.Action != "ping" && body.Action != "connect" && body.Action != "open" && body.Action != "nodes") || !body.Consent {
		fail(w, 400, errors.New("Подтвердите подключение к провайдеру"))
		return
	}
	provided := body.Link != ""
	if !provided {
		blob, e := os.ReadFile(secretPath)
		if e != nil {
			fail(w, 400, errors.New("Введите VPN-ссылку для этого пространства"))
			return
		}
		plain, e := protectLink(blob, true)
		if e != nil {
			fail(w, 400, errors.New("Windows не смогла открыть сохранённую подписку. Введите ссылку повторно"))
			return
		}
		body.Link = string(plain)
		clear(plain)
	}
	normalized, errNormalize := vpnhub.NormalizeImport(body.Link)
	if errNormalize != nil {
		fail(w, 400, errNormalize)
		return
	}
	body.Link = normalized
	if vpnhub.IsHappEncrypted(body.Link) {
		fail(w, 400, vpnhub.ErrEncryptedHapp)
		return
	}
	lines := []string{body.Link}
	if strings.HasPrefix(body.Link, "https://") {
		var e error
		deviceRoot := ""
		if body.DeviceID {
			deviceRoot = a.service.Root
		}
		lines, e = vpnhub.SubscriptionNodes(r.Context(), body.Link, deviceRoot)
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
		label := fmt.Sprintf("%s:%d", n["server"], n["port"])
		if u != nil && u.Fragment != "" {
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
	if id == "" && (body.Action == "connect" || body.Action == "open") {
		id = choices[0]["id"]
	}
	node := nodes[id]
	if node == nil {
		fail(w, 409, errors.New("Выберите сервер вручную. Автоматическая замена отключена."))
		return
	}
	if body.Action == "ping" {
		if node["type"] == "hysteria2" {
			fail(w, 400, errors.New("Этот сервер работает по UDP. TCP-пинг неприменим."))
			return
		}
		ms, e := nodeLatency(r.Context(), node)
		if e != nil {
			fail(w, 400, e)
			return
		}
		send(w, 200, map[string]any{"ms": ms})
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

	}
	if provided && body.Remember {
		blob, e := protectLink([]byte(body.Link), false)
		if e == nil {
			e = writeSubscription(secretPath, blob)
		}
		if e != nil {
			fail(w, 500, errors.New("Не удалось сохранить VPN-ссылку в профиле Windows"))
			return
		}
	} else if provided {
		if e := os.Remove(secretPath); e != nil && !os.IsNotExist(e) {
			fail(w, 500, e)
			return
		}
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(45 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Minute)
	defer cancel()
	_, pinErr := os.Stat(exitPin)
	if pinErr != nil && !os.IsNotExist(pinErr) {
		fail(w, 500, pinErr)
		return
	}
	if err = launchDesktop(ctx, vmRoot, body.Image, node, body.LockExit || pinErr == nil || (node["type"] == "socks5" && node["server"] == "127.0.0.1"), body.Action == "connect"); err != nil {
		fail(w, 400, err)
		return
	}
	if id != string(saved) {
		if err := writeSubscription(pinPath, []byte(id)); err != nil {
			if gatewayProcess != nil {
				_ = gatewayProcess.Process.Kill()
			}
			fail(w, 500, errors.New("Не удалось сохранить выбранный сервер"))
			return
		}
	}
	if body.Action == "connect" {
		send(w, 200, map[string]string{"message": "VPN подключён. Выход через сервер проверен.", "nodeID": id})
		return
	}
	send(w, 200, map[string]string{"message": "Окно Hyper-V открыто, локальный шлюз принимает соединения. Доступ к сервисам проверяется внутри гостя."})
}

func writeSubscription(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".subscription-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
