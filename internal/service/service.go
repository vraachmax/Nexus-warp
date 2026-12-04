package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"nexus-connect/internal/wg"
)

type Runner interface {
	Run(ctx context.Context, command string, args ...string) (string, error)
}
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

type Profile struct {
	Name           string `json:"name"`
	Connected      bool   `json:"connected"` // Interface up, NOT proof of working VPN
	LastHandshake  *int64 `json:"lastHandshake,omitempty"`
	HandshakeState string `json:"handshakeState"` // inactive|unknown|never|stale|recent
}
type Status struct {
	Platform   string    `json:"platform"`
	Backend    string    `json:"backend"`
	Root       bool      `json:"root"`
	Profiles   []Profile `json:"profiles"`
	Diagnostic string    `json:"diagnostic,omitempty"`
}
type Service struct {
	Root   string
	Runner Runner
	mu     sync.Mutex
}

func New(root string, runner Runner) (*Service, error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	for _, folder := range []string{"profiles", "pairs"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0700); err != nil {
			return nil, err
		}
	}
	return &Service{Root: root, Runner: runner}, nil
}
func (s *Service) path(name string) (string, error) {
	if !wg.ValidName(name) {
		return "", errors.New("имя: 1–15 букв, цифр, _ или -")
	}
	return filepath.Join(s.Root, "profiles", name+".conf"), nil
}
func safeWrite(path, body string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.WriteString(body); err != nil {
		_ = os.Remove(path)
		return err
	}
	return f.Sync()
}
// ErrInvalidProfile identifies validation failures without exposing configuration content.
var ErrInvalidProfile = errors.New("недопустимый профиль WireGuard")

func (s *Service) Import(name, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.path(name)
	if err != nil {
		return ErrInvalidProfile
	}
	normalized, err := wg.NormalizeClient(content)
	if err != nil {
		return ErrInvalidProfile
	}
	return safeWrite(path, normalized)
}
func (s *Service) Pair(name, host string, port int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.path(name)
	if err != nil {
		return "", err
	}
	serverPath := filepath.Join(s.Root, "pairs", name+"-server.conf")
	if _, err := os.Lstat(path); err == nil {
		return "", errors.New("профиль уже существует")
	}
	if _, err := os.Lstat(serverPath); err == nil {
		return "", errors.New("пара уже существует")
	}
	server, client, err := wg.GeneratePair(host, port)
	if err != nil {
		return "", err
	}
	if err := safeWrite(serverPath, server); err != nil {
		return "", err
	}
	if err := safeWrite(path, client); err != nil {
		_ = os.Remove(serverPath)
		return "", err
	}
	return server, nil
}
func (s *Service) run(cmd string, args ...string) (string, error) {
	if runtime.GOOS == "windows" && (cmd == "wg" || cmd == "wireguard") {
		cmd = filepath.Join(os.Getenv("ProgramFiles"), "WireGuard", cmd+".exe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.Runner.Run(ctx, cmd, args...)
}
func (s *Service) Connect(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return errors.New("автоматическое подключение пока поддерживает только Linux; для других ОС импортируйте профиль в официальное приложение WireGuard")
	}
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		_, err = s.run("wireguard", "/installtunnelservice", path)
		return err
	}
	_, err = s.run("wg-quick", "up", path)
	return err
}
func (s *Service) Disconnect(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return errors.New("автоматическое отключение пока поддерживает только Linux")
	}
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		_, err = s.run("wireguard", "/uninstalltunnelservice", name)
		return err
	}
	_, err = s.run("wg-quick", "down", path)
	return err
}
func (s *Service) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.path(name)
	if err != nil {
		return err
	}
	// Do not remove the config of an active interface; down needs the file.
	interfaces, e := s.run("wg", "show", "interfaces")
	if e != nil {
		return fmt.Errorf("не удалось проверить интерфейсы WireGuard: %w", e)
	}
	for _, v := range strings.Fields(interfaces) {
		if v == name {
			return errors.New("сначала отключите профиль")
		}
	}
	return os.Remove(path)
}
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := Status{Platform: runtime.GOOS, Backend: "wg-quick (Linux)", Root: os.Geteuid() == 0, Profiles: []Profile{}}
	if runtime.GOOS == "windows" {
		status.Backend = "WireGuard for Windows"
	}
	entries, err := os.ReadDir(filepath.Join(s.Root, "profiles"))
	if err != nil {
		status.Diagnostic = err.Error()
		return status
	}
	connected := map[string]bool{}
	ifaces, err := s.run("wg", "show", "interfaces")
	if err != nil {
		status.Diagnostic = "Команда wg недоступна или нет разрешения: " + err.Error()
	} else {
		for _, v := range strings.Fields(ifaces) {
			connected[v] = true
		}
	}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".conf")
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".conf") || !wg.ValidName(name) {
			continue
		}
		p := Profile{Name: name, Connected: connected[name], HandshakeState: "inactive"}
		if err != nil {
			p.HandshakeState = "unknown"
		}
		if p.Connected {
			p.HandshakeState = "unknown"
			hs, e := s.run("wg", "show", name, "latest-handshakes")
			if e == nil {
				p.HandshakeState, p.LastHandshake = HandshakeHealth(hs, time.Now())
			}
		}
		status.Profiles = append(status.Profiles, p)
	}
	sort.Slice(status.Profiles, func(i, j int) bool { return status.Profiles[i].Name < status.Profiles[j].Name })
	return status
}
