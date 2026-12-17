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

//go:embed desktop/guest-apps-state.ps1
var guestAppsStateScript string

//go:embed desktop/preflight.ps1
var preflightScript string

var desktopLock sync.Mutex
var gatewayProcess *exec.Cmd
var gatewayDone chan struct{}
var gatewayNotice string

// Parse only transports we implement. Unsupported nodes never become direct routes.
var (
	errMalformedCatalogParameters = errors.New("Параметры VPN-профиля отсутствуют или некорректны")
	errUnsupportedCatalogSecurity = errors.New("Режим безопасности VPN-профиля не поддерживается")
	errUnsupportedCatalogTransport = errors.New("Транспорт или его параметры не поддерживаются")
)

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
	u, e := url.Parse(line)
	if e != nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" || (u.Scheme != "vless" && u.Scheme != "trojan") {
		return nil, errMalformedCatalogParameters
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {return nil, errMalformedCatalogParameters}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return nil, errMalformedCatalogParameters
	}
	security, pin := q.Get("security"), ""
	if u.Scheme == "vless" {
		security, pin, e = vlessShareSecurity(q)
		if e != nil { return nil, e }
		// Downstream gRPC validation must see the same canonical REALITY mode.
		q.Set("security", security)
	} else if security != "tls" && security != "" {
		return nil, errUnsupportedCatalogSecurity
	}
	transport := q.Get("type")
	grpcOption := q.Has("serviceName") || q.Has("authority") ||
		q.Get("mode") == grpcMultiMode || q.Get("mode") == "gun" || q.Get("mode") == "guna"
	if u.Scheme == "vless" && transport != "grpc" && grpcOption {
		if transport == "" { return nil, errMalformedCatalogParameters }
		return nil, errUnsupportedCatalogTransport
	}
	if transport == "" {
		transport = "tcp"
	}
	if transport == "raw" { transport = "tcp" }
	if transport == "splithttp" { transport = "xhttp" }
	if transport != "tcp" && transport != "ws" && transport != "grpc" && transport != "xhttp" && transport != "httpupgrade" {
		return nil, errUnsupportedCatalogTransport
	}
	// Do not silently ignore options that affect the new transport's semantics.
	if transport == "xhttp" || transport == "httpupgrade" {
		for k, values := range q {
			if len(values)!=1 { return nil, errMalformedCatalogParameters }
			switch k {
			case "type","security","sni","fp","pcs","pbk","sid","flow","alpn","host","path","mode","encryption","udp":
			default: return nil, errUnsupportedCatalogTransport
			}
		}
		if u.Scheme == "trojan" && q.Get("encryption")!="" && q.Get("encryption")!="none" { return nil, errUnsupportedCatalogSecurity }
		if transport=="httpupgrade" && q.Get("mode")!="" { return nil, errUnsupportedCatalogTransport }
	}
	if transport=="xhttp" && u.Scheme!="vless" { return nil, errUnsupportedCatalogTransport }
	if u.Scheme == "vless" && q.Has("encryption") && q.Get("encryption") != "none" {
		if q.Get("encryption") == "" { return nil, errMalformedCatalogParameters }
		return nil, errUnsupportedCatalogEncryption
	}
	n := map[string]any{"name": "Nexus tunnel", "type": u.Scheme, "server": u.Hostname(), "port": port, "network": transport, "tls": true, "skip-cert-verify": false}
	if udp:=q.Get("udp");udp!=""{
  if udp!="true"&&udp!="false"{return nil,errMalformedCatalogParameters}
  n["udp"]=udp=="true"
 }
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
	if pins, present := q["pcs"]; u.Scheme == "trojan" && present {
		if len(pins) != 1 { return nil, errMalformedCatalogParameters }
		var valid bool
		pin, valid = normalizePeerPin(pins[0])
		if !valid { return nil, errMalformedCatalogParameters }
	}
	if pin != "" { n["fingerprint"] = pin }
    if fp := q.Get("fp"); fp != "" {
		n["client-fingerprint"] = fp
	}
	if security == "reality" {
		if q.Get("pbk") == "" || q.Get("sni") == "" {
			return nil, errMalformedCatalogParameters
		}
		n["reality-opts"] = map[string]string{"public-key": q.Get("pbk"), "short-id": q.Get("sid")}
		if q.Get("fp") == "" {
			n["client-fingerprint"] = "chrome"
		}
	}
	if transport == "grpc" {
		options, err := grpcNodeOptions(u, q)
		if err != nil { return nil, err }
		n["grpc-opts"] = options
	}
	if alpn := q.Get("alpn"); alpn != "" {
		n["alpn"] = strings.Split(alpn, ",")
	}
	if transport == "ws" {
		n["ws-opts"] = map[string]any{"path": q.Get("path"), "headers": map[string]string{"Host": q.Get("host")}}
	}
	if transport=="xhttp" {
		mode:=q.Get("mode")
		switch mode {case "", "auto","stream-one","stream-up","packet-up": default:return nil, errUnsupportedCatalogTransport}
		opts:=map[string]any{}
		if v:=q.Get("path");v!=""{opts["path"]=v}
		if v:=q.Get("host");v!=""{opts["host"]=v}
		if mode!=""{opts["mode"]=mode}
		n["xhttp-opts"]=opts
	}
	if transport=="httpupgrade" {
		n["network"]="ws"
		opts:=map[string]any{"v2ray-http-upgrade":true}
		if v:=q.Get("path");v!=""{opts["path"]=v}
		if v:=q.Get("host");v!=""{opts["headers"]=map[string]string{"Host":v}}
		n["ws-opts"]=opts
	}
	return n, nil
}
func gatewayConfig(n map[string]any, port int) []byte {
	data, _ := json.Marshal(map[string]any{"port": port, "allow-lan": false, "bind-address": "127.0.0.1", "mode": "rule", "log-level": "silent", "ipv6": false, "proxies": []any{n}, "rules": []string{"MATCH,Nexus tunnel"}})
	return data
}
func launchDesktop(ctx context.Context, root, image string, node map[string]any, lockExit bool) error {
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
	// Hold an ephemeral port until the verified core is ready to start.
	portLease, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer portLease.Close()
	upstream := portLease.Addr().String()
	config := filepath.Join(temp, "config.yaml")
	if err = os.WriteFile(config, gatewayConfig(node, portLease.Addr().(*net.TCPAddr).Port), 0600); err != nil {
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
	if controllerServiceMode { setup.Args = append(setup.Args, "-Headless") }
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
	listenerOwned := true
	defer func() {
		if listenerOwned {
			listener.Close()
		}
	}()
	portLease.Close()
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
		listener.Close()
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
		conn, e := net.DialTimeout("tcp4", upstream, 100*time.Millisecond)
		if e == nil {
			conn.Close()
			pin := filepath.Join(root, "exit-ip")
			if lockExit {
				ip, e := observeExit(ctx, upstream)
				if e == nil {
					e = verifyExit(pin, ip)
				}
				if e != nil {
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
			gatewayNotice = ""
			listenerOwned = false
			go serveGuest(listener, upstream)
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
		Link, Image, Action, NodeID, PreviousID, Backup string
		LockExit, Consent, Remember, DeviceID           bool
		GuestApps                                      bool
	}
	if e := decode(w, r, &body); e != nil {
		fail(w, 400, e)
		return
	}
	if runtime.GOOS != "windows" {
		fail(w, 400, errors.New("Постоянное пространство требует Windows с Hyper-V"))
		return
	}
	if body.Action == "enable-hyperv" {
		if !controllerServiceMode || !body.Consent { fail(w, 403, errors.New("Подтвердите установку Hyper-V в NEXUS")); return }
		if !desktopLock.TryLock() { fail(w, 409, errors.New("Операция уже выполняется")); return }
		defer desktopLock.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -All -NoRestart | Out-Null")
		if err := cmd.Run(); err != nil { fail(w, 500, errors.New("Hyper-V не включён. Проверьте редакцию Windows, виртуализацию и компоненты ОС.")); return }
		send(w, 200, map[string]string{"message":"Компоненты Hyper-V включены. Может потребоваться перезагрузка."})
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
		output, err := exec.CommandContext(r.Context(), shell, "-STA", "-NoProfile", "-Command", script).Output()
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
	if !desktopLock.TryLock() {
		fail(w, 409, errors.New("Операция уже выполняется"))
		return
	}
	defer desktopLock.Unlock()
	if body.Action=="open" && tunOccupied(){fail(w,409,errors.New("Сначала отключите системный TUN"));return}
	vmRoot := filepath.Join(a.service.Root, "desktop-vm")
	exitPin := filepath.Join(vmRoot, "exit-ip")
	if body.Action == "state" && body.GuestApps {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", guestAppsStateScript)
		exe, err := os.Executable()
		if err != nil {
			send(w, 200, map[string]string{"guest": "unavailable"})
			return
		}
		cmd.Env = append(os.Environ(), "NEXUS_VM_ROOT="+vmRoot, "NEXUS_SETUP_ISO="+filepath.Join(filepath.Dir(exe), "NexusSetup.iso"))
		output, err := cmd.Output()
		state := strings.TrimSpace(string(output))
		if err != nil || (state != "ready" && state != "stopped" && state != "viewer-missing" && state != "media-missing") {
			state = "unavailable"
		}
		send(w, 200, map[string]string{"guest": state})
		return
	}
	if body.Action == "state" {
		_, e := os.Stat(filepath.Join(a.service.Root, "subscription.dpapi"))
		pin, _ := os.ReadFile(exitPin)
		_, diskErr := os.Stat(filepath.Join(vmRoot, "Desktop.vhdx"))
		send(w, 200, map[string]any{"prepared": diskErr == nil, "connected": gatewayProcess != nil, "saved": e == nil, "ip": string(pin), "notice": gatewayNotice})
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
			gatewayProcess = nil
		}
		send(w, 200, map[string]string{"message": "Шлюз остановлен. Диск пространства сохранён."})
		return
	}
	if (body.Action != "open" && body.Action != "nodes") || !body.Consent {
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
	normalized, nodes, choices, _, err := loadNodeCatalog(r.Context(), a.service.Root, body.Link, body.DeviceID, false)
	if err != nil {
		fail(w, 400, err)
		return
	}
	body.Link = normalized
	pinPath := filepath.Join(a.service.Root, "ai-node.id")
	saved, err := os.ReadFile(pinPath)
	if err != nil && !os.IsNotExist(err) {
		fail(w, 500, err)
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
	if err = launchDesktop(ctx, vmRoot, body.Image, node, body.LockExit || pinErr == nil || (node["type"] == "socks5" && node["server"] == "127.0.0.1")); err != nil {
		fail(w, 400, err)
		return
	}
	send(w, 200, map[string]string{"message": "Виртуальная машина запущена, локальный шлюз принимает соединения. Доступ к сервисам проверяется внутри гостя."})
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
