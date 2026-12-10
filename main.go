package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"nexus-connect/internal/desktopshield"
	"nexus-connect/internal/service"
	"nexus-connect/internal/vpnhub"
)

//go:embed web/*
var assets embed.FS

type api struct {
	service *service.Service
	token   string
	origin  string
}

func main() {
	root, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	data := flag.String("data-dir", filepath.Join(root, "nexus-connect"), "directory for private WireGuard configs")
	listen := flag.String("listen", "127.0.0.1:8765", "local dashboard address (loopback only)")
	openBrowser := flag.Bool("open-browser", true, "open the application window (Windows) or browser")
	serviceAction := flag.String("service-action", "", "Windows controller service: run, install, stop, remove")
	signalChild := flag.Int("signal-xray-child",0,"internal console signal helper")
	flag.Parse()
	if *signalChild != 0 { if signalXrayConsole(*signalChild)!=nil{os.Exit(2)};return }
	if *serviceAction != "" {
		if err := windowsServiceAction(*serviceAction); err != nil { log.Fatal(err) }
		return
	}
	host, port, err := net.SplitHostPort(*listen)
	if err != nil || host != "127.0.0.1" {
		log.Fatal("панель должна слушать только 127.0.0.1:PORT")
	}
	if p, e := strconv.Atoi(port); e != nil || p < 1 || p > 65535 {
		log.Fatal("неверный порт")
	}
	svc, err := service.New(*data, nil)
	if err != nil {
		log.Fatal(err)
	}
	tokenBytes := make([]byte, 32)
	if _, err = rand.Read(tokenBytes); err != nil {
		log.Fatal(err)
	}
	a := &api{service: svc, token: base64.RawURLEncoding.EncodeToString(tokenBytes), origin: "http://" + *listen}
	mux := http.NewServeMux()
	files, e := fs.Sub(assets, "web")
	if e != nil {
		log.Fatal(e)
	}
	static := http.FileServer(http.FS(files))
	mux.HandleFunc("/api/bootstrap", a.bootstrap)
	mux.HandleFunc("/api/subscription-import", a.protected(a.importSubscription))
	mux.HandleFunc("/api/subscription-preview", a.protected(a.subscriptionPreview))
	mux.HandleFunc("/api/desktop-space", a.protected(a.desktopSpace))
	mux.HandleFunc("/api/sandbox/launch", a.protected(a.launchSandbox))
	mux.HandleFunc("/api/status", a.protected(a.status))
	mux.HandleFunc("/api/desktop-shield", a.protected(a.desktopShield))
	mux.HandleFunc("/api/desktop-shield/windows-template", a.protected(a.windowsTemplate))
	mux.HandleFunc("/api/profiles", a.protected(a.profiles))
	mux.HandleFunc("/api/profiles/", a.protected(a.profileByName))
	mux.HandleFunc("/api/pairs", a.protected(a.pairs))
	mux.HandleFunc("/api/connect", a.protected(a.connect))
	mux.HandleFunc("/api/disconnect", a.protected(a.disconnect))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/style.css" && r.URL.Path != "/app.js" && r.URL.Path != "/alpine.jpg" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		static.ServeHTTP(w, r)
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Enforce both loopback binding and Host to avoid DNS rebinding from websites.
		h, _, e := net.SplitHostPort(r.Host)
		if e != nil || (h != "127.0.0.1" && h != "localhost") {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != a.origin && o != "http://localhost:"+port {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 25 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 50 * time.Second}
	listener, err := net.Listen("tcp4", *listen)
	if err != nil {
		showStartupError("NEXUS уже открыт или порт 8765 занят. Закройте предыдущую версию и повторите запуск.")
		log.Fatal("не удалось запустить локальную панель: ", err)
	}
	log.Printf("NEXUS Connect 0.5.7 preview | http://%s | configs: %s", *listen, *data)
	log.Print("Для включения туннеля на Linux нужны wg, wg-quick и права администратора. Не открывайте панель в интернет.")
	if *openBrowser && runtime.GOOS == "windows" {
		go func() {
			if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Print(err)
			}
		}()
		err := runDesktop("http://"+*listen, *data)
		_ = srv.Close()
		if err != nil {
			showStartupError(err.Error())
			log.Print(err)
		}
		return
	}
	if *openBrowser {
		go func() {
			if err := launchBrowser("http://" + *listen); err != nil {
				log.Print(err)
			}
		}()
	}
	log.Fatal(srv.Serve(listener))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, err error) {
	send(w, status, map[string]string{"error": err.Error()})
}
func method(w http.ResponseWriter, r *http.Request, expect string) bool {
	if r.Method != expect {
		w.Header().Set("Allow", expect)
		fail(w, 405, errors.New("метод не поддерживается"))
		return false
	}
	return true
}
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 24000)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var rest any
	if err := dec.Decode(&rest); !errors.Is(err, io.EOF) {
		return errors.New("после объекта обнаружены дополнительные данные")
	}
	return nil
}
func (a *api) bootstrap(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	send(w, 200, map[string]string{"token": a.token, "product": "NEXUS Connect", "version": "0.5.7-preview.1"})
}
func (a *api) protected(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		given := r.Header.Get("X-Nexus-Token")
		if subtle.ConstantTimeCompare([]byte(given), []byte(a.token)) != 1 {
			fail(w, 401, errors.New("нет локального токена доступа"))
			return
		}
		// Header must originate from same-origin JS; cross-site forms cannot send it.
		next(w, r)
	}
}
func (a *api) status(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	send(w, 200, a.service.Status())
}
func (a *api) profiles(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Name   string `json:"name"`
		Config string `json:"config"`
	}
	if err := decode(w, r, &body); err != nil {
		send(w, 400, map[string]string{"code": "profile_invalid", "error": "Проверьте имя и формат профиля WireGuard."})
		return
	}
	if err := a.service.Import(body.Name, body.Config); err != nil {
		code, message := "profile_store_failed", "Не удалось сохранить профиль WireGuard."
		switch {
		case errors.Is(err, os.ErrExist):
			code, message = "profile_exists", "Профиль с таким именем уже существует."
		case errors.Is(err, service.ErrInvalidProfile):
			code, message = "profile_invalid", "Проверьте имя и формат профиля WireGuard."
		}
		send(w, 400, map[string]string{"code": code, "error": message})
		return
	}
	send(w, 201, map[string]string{"name": body.Name, "message": "Профиль импортирован"})
}
func (a *api) profileByName(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "DELETE") {
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/profiles/")
	if err := a.service.Delete(name); err != nil {
		fail(w, 400, err)
		return
	}
	send(w, 200, map[string]string{"message": "Профиль удалён"})
}
func (a *api) pairs(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Name string `json:"name"`
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	config, err := a.service.Pair(body.Name, body.Host, body.Port)
	if err != nil {
		fail(w, 400, err)
		return
	}
	send(w, 201, map[string]string{"message": "Пара создана. Сервер пока нужно настроить вручную.", "serverConfig": config, "name": body.Name})
}
func (a *api) connect(w http.ResponseWriter, r *http.Request)    { a.toggle(w, r, true) }
func (a *api) disconnect(w http.ResponseWriter, r *http.Request) { a.toggle(w, r, false) }
func (a *api) toggle(w http.ResponseWriter, r *http.Request, on bool) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	var err error
	if on {
		if tunOccupied(){fail(w,409,errors.New("Сначала отключите системный TUN"));return}
		err = a.service.Connect(body.Name)
	} else {
		err = a.service.Disconnect(body.Name)
	}
	if err != nil {
		fail(w, 400, err)
		return
	}
	send(w, 200, map[string]string{"message": "Команда выполнена"})
}

// desktopShield reports capabilities, not a fabricated privacy score. No
// changes are applied to other applications or the user's machine.
func (a *api) desktopShield(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	send(w, 200, desktopshield.Inspect())
}
func (a *api) windowsTemplate(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	online := r.URL.Query().Get("online") == "true"
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=nexus-shield.wsb")
	_, _ = io.WriteString(w, desktopshield.WindowsSandboxTemplate(online))
}

// launchBrowser opens only the local loopback dashboard. No external network
// request, telemetry, or machine-wide setting is performed by this helper.
func launchBrowser(url string) error {
	var command string
	var args []string
	switch runtime.GOOS {
	case "windows":
		command, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		command, args = "open", []string{url}
	default:
		command, args = "xdg-open", []string{url}
	}
	return exec.Command(command, args...).Start()
}

func (a *api) subscriptionPreview(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Link    string `json:"link"`
		Consent bool   `json:"consent"`
		DeviceID bool `json:"deviceID"`
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, errors.New("неверный запрос"))
		return
	}
	if !body.Consent {
		fail(w, 400, errors.New("подтвердите запрос к провайдеру подписки"))
		return
	}
	normalized, err := vpnhub.NormalizeImport(body.Link)
	if err != nil {
		catalogImportError(w, err)
		return
	}
	if vpnhub.IsHappEncrypted(normalized) {
		catalogImportError(w, vpnhub.ErrEncryptedHapp)
		return
	}
	ctx := r.Context()
	if body.DeviceID && strings.HasPrefix(normalized, "https://") {
		if a.service == nil {
			writeCatalogError(w, 400, "catalog-input", "Проверьте параметры импорта")
			return
		}
		ctx, err = vpnhub.WithDeviceRegistration(ctx, a.service.Root, normalized)
		if err != nil {
			catalogImportError(w, err)
			return
		}
	}
	candidates, err := subscriptionCandidates(ctx, "", normalized, false)
	if err != nil && candidates.Reason == "" {
		catalogImportError(w, err)
		return
	}
	_, rows, diagnostic := evaluateCatalog(candidates, true)
	if diagnostic.Reason != "" {
		writeCatalogDiagnostic(w, diagnostic)
		return
	}
	protocols := make(map[string]int)
	for _, row := range rows {
		protocols[row["protocol"]]++
	}
	send(w, 200, map[string]any{
		"protocols": protocols, "format": diagnostic.Format, "skipped": diagnostic.Skipped,
		"diagnostic": diagnostic, "connected": false,
	})
}
