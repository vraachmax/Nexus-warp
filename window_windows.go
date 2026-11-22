//go:build windows

package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	webview "github.com/jchv/go-webview2"
)

func init() { runtime.LockOSThread() }

func runDesktop(url, data string) error {
	w := webview.NewWithOptions(webview.WebViewOptions{
		DataPath: filepath.Join(data, "desktop-profile"), AutoFocus: true,
		WindowOptions: webview.WindowOptions{Title: "NEXUS", Width: 1220, Height: 760, Center: true},
	})
	if w == nil {
		return errors.New("Не удалось открыть окно NEXUS. Установите Microsoft Edge WebView2 Runtime и повторите запуск.")
	}
	defer w.Destroy()
	w.Navigate(url)
	w.Run()
	return nil
}

func showStartupError(message string) {
	text, _ := syscall.UTF16PtrFromString(message)
	title, _ := syscall.UTF16PtrFromString("NEXUS")
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}
