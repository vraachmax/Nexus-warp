// Package desktopshield provides an explicit, fail-closed process isolation
// plan. This is not a host-wide interceptor, a VPN, or a geo-location spoof.
package desktopshield

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type Status struct {
	Platform                 string   `json:"platform"`
	Mode                     string   `json:"mode"`
	LinuxBubblewrapInstalled bool     `json:"linuxBubblewrapInstalled"`
	SupportedNow             bool     `json:"supportedNow"`
	MCPIsolation             string   `json:"mcpIsolation"`
	NetworkIsolation         string   `json:"networkIsolation"`
	Limitations              []string `json:"limitations"`
}

func Inspect() Status {
	s := Status{Platform: runtime.GOOS, MCPIsolation: "MCP не является песочницей. Нужны отдельные права процесса, каталог проекта и ограничения сети.", Limitations: []string{
		"NEXUS не может отозвать права, которые уже есть у стороннего процесса.",
		"Если приложение имеет полный доступ к реальному диску, локальные настройки и документы могут раскрывать регион.",
		"Когда сеть разрешена, IP и другие сетевые сигналы могут раскрывать местоположение; VPN не гарантирует анонимность.",
	}}
	switch runtime.GOOS {
	case "linux":
		_, err := exec.LookPath("bwrap")
		s.LinuxBubblewrapInstalled = err == nil
		s.SupportedNow = s.LinuxBubblewrapInstalled
		s.Mode = "Реальный запуск изолированных CLI/MCP-процессов через bubblewrap (без GUI/DBus)."
		s.NetworkIsolation = "По умолчанию сеть отключена; отдельный режим --online явно наследует сеть хоста."
	case "windows":
		s.Mode = "Генерация конфигурации Windows Sandbox; запуск приложения внутри неё выполняет сам пользователь."
		s.NetworkIsolation = "По умолчанию сеть отключена; онлайн-шаблон допускает сеть без гарантии VPN-маршрута."
	case "darwin":
		s.Mode = "Документированная настройка macOS Privacy & Security и отдельной VM; принудительный sandbox-лаунчер пока отсутствует."
		s.NetworkIsolation = "Не применяется принудительно. Для изоляции использовать VM с отдельным сетевым профилем."
	default:
		s.Mode = "Принудительная изоляция на этой платформе не реализована."
		s.NetworkIsolation = "Не реализована."
	}
	return s
}

// LaunchOptions are applied only to a new process started by NEXUS. They do not
// change an app already running on the host.
type LaunchOptions struct {
	Online         bool
	Workspace      string // Optional single directory exposed inside sandbox as /workspace
	WriteWorkspace bool
	IsolatedHome   string // Dedicated, user-created directory; never host $HOME
	Command        []string
}

// BuildLinuxArgs returns bubblewrap argv. All arguments are individual strings:
// shell interpolation, command substitution and glob expansion never occur.
func BuildLinuxArgs(o LaunchOptions) ([]string, error) {
	if len(o.Command) == 0 || strings.TrimSpace(o.Command[0]) == "" {
		return nil, errors.New("укажите команду после --")
	}
	if o.WriteWorkspace && o.Workspace == "" {
		return nil, errors.New("запись невозможна без выбранного каталога")
	}
	args := []string{"--die-with-parent", "--new-session", "--unshare-all", "--clearenv", "--hostname", "nexus-shield"}
	if o.Online {
		args = append(args, "--share-net")
	}
	// Only public OS code and libraries are visible. Host /home, /etc, /run,
	// /var, credential stores and IPC sockets are NOT mapped in.
	for _, mount := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/lib32", "/libx32"} {
		info, err := os.Lstat(mount)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mount, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, e := os.Readlink(mount)
			if e != nil {
				return nil, e
			}
			// Preserve standard symlinks only if their destination is inside OS paths.
			if strings.HasPrefix(target, "/home/") || strings.HasPrefix(target, "/run/") || strings.HasPrefix(target, "/tmp/") {
				return nil, errors.New("небезопасная системная ссылка")
			}
			args = append(args, "--symlink", target, mount)
		} else if info.IsDir() {
			args = append(args, "--ro-bind", mount, mount)
		}
	}
	args = append(args, "--dir", "/etc", "--dir", "/run", "--tmpfs", "/home", "--dir", "/home/nexus", "--tmpfs", "/tmp", "--proc", "/proc", "--dev", "/dev")
	if o.IsolatedHome != "" {
		identity, err := filepath.Abs(o.IsolatedHome)
		if err != nil {
			return nil, err
		}
		st, err := os.Lstat(identity)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("изолированный HOME должен быть настоящим каталогом")
		}
		home, _ := os.UserHomeDir()
		home, _ = filepath.EvalSymlinks(home)
		if identity == "/" || identity == home || identity == "/home" || identity == "/root" {
			return nil, errors.New("нельзя использовать настоящий домашний каталог как HOME песочницы")
		}
		args = append(args, "--bind", identity, "/home/nexus")
	}
	// CA certificates and DNS only when user explicitly enables network.
	if o.Online {
		for _, p := range []string{"/etc/ssl/certs", "/etc/resolv.conf", "/etc/nsswitch.conf", "/etc/hosts"} {
			if _, err := os.Stat(p); err == nil {
				args = append(args, "--ro-bind", p, p)
			}
		}
	}
	if o.Workspace != "" {
		root, err := filepath.EvalSymlinks(o.Workspace)
		if err != nil {
			return nil, fmt.Errorf("каталог: %w", err)
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(root)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("workspace должен быть каталогом")
		}
		home, _ := os.UserHomeDir()
		home, _ = filepath.EvalSymlinks(home)
		if root == "/" || root == "/home" || root == "/Users" || root == "/root" || root == home || root == "/etc" || root == "/var" || root == "/run" || root == "/tmp" || root == "/usr" {
			return nil, errors.New("нельзя открыть целиком диск, домашнюю или системную папку")
		}
		// Home subdirectories are allowed only by an explicit, narrow path.
		bind := "--ro-bind"
		if o.WriteWorkspace {
			bind = "--bind"
		}
		args = append(args, bind, root, "/workspace")
	}
	args = append(args, "--setenv", "HOME", "/home/nexus", "--setenv", "USER", "nexus", "--setenv", "LOGNAME", "nexus", "--setenv", "TZ", "UTC", "--setenv", "LANG", "C.UTF-8", "--setenv", "PATH", "/home/nexus/.local/bin:/home/nexus/.npm-global/bin:/usr/local/bin:/usr/bin:/bin", "--setenv", "XDG_CONFIG_HOME", "/home/nexus/.config")
	if o.Workspace != "" {
		args = append(args, "--chdir", "/workspace")
	} else {
		args = append(args, "--chdir", "/home/nexus")
	}
	args = append(args, "--")
	args = append(args, o.Command...)
	return args, nil
}

// WindowsSandboxTemplate exposes no host folders or clipboard, audio/video,
// printer or GPU devices. With online=true, the guest has network connectivity.
// It does NOT guarantee the host's VPN is used by the guest.
func WindowsSandboxTemplate(online bool) string {
	net := "Disable"
	if online {
		net = "Enable"
	}
	return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" +
		"<Configuration>\n" +
		"  <vGPU>Disable</vGPU>\n" +
		"  <Networking>" + net + "</Networking>\n" +
		"  <AudioInput>Disable</AudioInput>\n" +
		"  <VideoInput>Disable</VideoInput>\n" +
		"  <ProtectedClient>Enable</ProtectedClient>\n" +
		"  <PrinterRedirection>Disable</PrinterRedirection>\n" +
		"  <ClipboardRedirection>Disable</ClipboardRedirection>\n" +
		"</Configuration>\n"
}
