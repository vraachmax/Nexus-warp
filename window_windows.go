//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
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

func openSubscription(uri string) error {
	target, err := syscall.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, 1)
}

func bindGateway(pid int) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (func(), error) { windows.CloseHandle(job); return nil, e }
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return fail(err)
	}
	child, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fail(err)
	}
	defer windows.CloseHandle(child)
	if err = windows.AssignProcessToJobObject(job, child); err != nil {
		return fail(err)
	}
	return func() { windows.CloseHandle(job) }, nil
}

// DPAPI scopes the saved provider secret to the current Windows account.
func protectLink(data []byte, decrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("Пустые данные подписки")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if decrypt {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out)
	} else {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out)
	}
	runtime.KeepAlive(data)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}

func configureConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
}

func backgroundCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
func networkAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// A normal Explorer launch needs elevation for both Wintun and Hyper-V.
func elevateDesktopLaunch() (bool, error) {
	if len(os.Args) != 1 || networkAdmin() {
		return false, nil
	}
	path, err := os.Executable()
	if err != nil {
		return false, err
	}
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	return true, windows.ShellExecute(0, verb, target, nil, nil, 1)
}
