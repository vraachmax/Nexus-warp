package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"net/http"
	"net/netip"
	"nexus-connect/internal/vpnhub"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"

	"nexus-connect/internal/desktopshield"
)

//go:embed guest/start.ps1
var guestStartup string

func sandboxConfig(tool string, online bool, gateway string) (string, error) {
	targets := map[string]string{"chatgpt": "https://chatgpt.com", "claude": "https://claude.ai", "codex": "https://chatgpt.com/codex"}
	config := desktopshield.WindowsSandboxTemplate(online)
	if tool == "shield" && !online {
		return config, nil
	}
	target, ok := targets[tool]
	if !ok || !online {
		return "", errors.New("Для выбранного AI-сервиса разрешите сеть гостевой системы")
	}
	endpoint, err := netip.ParseAddrPort(gateway)
	if err != nil || !endpoint.Addr().Is4() || !vpnhub.PublicAddress(endpoint.Addr()) || endpoint.Port() == 0 {
		return "", errors.New("Укажите публичный IPv4 и порт доверенного HTTPS-прокси с сертификатом на этот IP")
	}
	script := strings.NewReplacer("__IP__", endpoint.Addr().String(), "__PORT__", strconv.Itoa(int(endpoint.Port())), "__URL__", target).Replace(guestStartup)
	var encoded bytes.Buffer
	for _, word := range utf16.Encode([]rune(script)) {
		_ = binary.Write(&encoded, binary.LittleEndian, word)
	}
	command := "<LogonCommand><Command>powershell.exe -NoProfile -EncodedCommand " + base64.StdEncoding.EncodeToString(encoded.Bytes()) + "</Command></LogonCommand>"
	return strings.Replace(config, "</Configuration>", command+"</Configuration>", 1), nil
}

func (a *api) launchSandbox(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Tool    string
		Online  bool
		Gateway string
		Persist bool
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	config, err := sandboxConfig(body.Tool, body.Online, body.Gateway)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if runtime.GOOS != "windows" {
		fail(w, 400, errors.New("Запуск Windows Sandbox доступен в Windows"))
		return
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsSandbox.exe")
	if _, err = os.Stat(exe); err != nil {
		fail(w, 400, errors.New("Включите компонент Windows Sandbox и виртуализацию, затем перезапустите Windows"))
		return
	}
	var folders string
	if body.Tool != "shield" {
		runtimeDir := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application")
		if _, err := os.Stat(filepath.Join(runtimeDir, "msedge.exe")); err != nil {
			fail(w, 400, errors.New("Установите Microsoft Edge в Windows для движка браузера Nexus"))
			return
		}
		var escaped bytes.Buffer
		_ = xml.EscapeText(&escaped, []byte(runtimeDir))
		folders = "<MappedFolder><HostFolder>" + escaped.String() + "</HostFolder><SandboxFolder>C:\u005cNexusRuntime</SandboxFolder><ReadOnly>true</ReadOnly></MappedFolder>"
	}
	if body.Persist {
		if body.Tool == "shield" {
			fail(w, 400, errors.New("Офлайн-песочница не открывает общие каталоги"))
			return
		}
		project, err := filepath.Abs(filepath.Join(a.service.Root, "ai-projects"))
		if err != nil {
			fail(w, 500, err)
			return
		}
		if err = os.MkdirAll(project, 0700); err != nil {
			fail(w, 500, err)
			return
		}
		var escaped bytes.Buffer
		if err = xml.EscapeText(&escaped, []byte(project)); err != nil {
			fail(w, 500, err)
			return
		}
		folders += "<MappedFolder><HostFolder>" + escaped.String() + "</HostFolder><SandboxFolder>C:\u005cProjects</SandboxFolder><ReadOnly>false</ReadOnly></MappedFolder>"

	}
	if folders != "" {
		config = strings.Replace(config, "</Configuration>", "<MappedFolders>"+folders+"</MappedFolders></Configuration>", 1)
	}
	file, err := os.CreateTemp("", "nexus-*.wsb")
	if err != nil {
		fail(w, 500, err)
		return
	}
	_, err = file.WriteString(config)
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	cmd := exec.Command(exe, file.Name())
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		os.Remove(file.Name())
		fail(w, 500, err)
		return
	}
	go func() { _ = cmd.Wait(); _ = os.Remove(file.Name()) }()
	send(w, 202, map[string]string{"message": "Windows приняла команду запуска. Проверьте окно песочницы."})
}
