// The elevated installer calls this once, from its successful interactive
// finish page. The only possible child is the installed NEXUS desktop.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	shellWindow     = user32.NewProc("GetShellWindow")
	windowPID       = user32.NewProc("GetWindowThreadProcessId")
	queryImage      = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
	createWithToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateProcessWithTokenW")
)

func sessionOf(pid uint32) (uint32, bool) {
	var session uint32
	err := windows.ProcessIdToSessionId(pid, &session)
	return session, err == nil && session != 0
}

func ordinaryToken(token windows.Token) (*windows.SID, bool) {
	var elevated, size uint32
	if windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &size) != nil || elevated != 0 {
		return nil, false
	}
	var label [128]byte
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &size); err != windows.ERROR_INSUFFICIENT_BUFFER ||
		size < uint32(unsafe.Sizeof(windows.Tokenmandatorylabel{})) || size > uint32(len(label)) {
		return nil, false
	}
	if windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &label[0], size, &size) != nil {
		return nil, false
	}
	integrity := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&label[0])).Label.Sid
	if !integrity.IsValid() || integrity.String() != "S-1-16-8192" {
		return nil, false
	}
	user, err := token.GetTokenUser()
	if err != nil || !user.User.Sid.IsValid() || strings.HasPrefix(user.User.Sid.String(), "S-1-5-80-") {
		return nil, false
	}
	switch user.User.Sid.String() {
	case "S-1-5-18", "S-1-5-19", "S-1-5-20":
		return nil, false
	}
	return user.User.Sid, true
}

func launch() bool {
	session, ok := sessionOf(windows.GetCurrentProcessId())
	if !ok {
		return false
	}
	window, _, _ := shellWindow.Call()
	if window == 0 {
		return false
	}
	var pid uint32
	if thread, _, _ := windowPID.Call(window, uintptr(unsafe.Pointer(&pid))); thread == 0 || pid == 0 {
		return false
	}
	shellSession, ok := sessionOf(pid)
	if !ok || shellSession != session {
		return false
	}
	shell, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(shell)
	systemRoot, err := windows.GetWindowsDirectory()
	if err != nil {
		return false
	}
	var image [32768]uint16
	size := uint32(len(image))
	result, _, _ := queryImage.Call(uintptr(shell), 0, uintptr(unsafe.Pointer(&image[0])), uintptr(unsafe.Pointer(&size)))
	if result == 0 || !strings.EqualFold(windows.UTF16ToString(image[:]), filepath.Join(systemRoot, "explorer.exe")) {
		return false
	}
	var shellToken windows.Token
	if windows.OpenProcessToken(shell, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &shellToken) != nil {
		return false
	}
	defer shellToken.Close()
	user, ok := ordinaryToken(shellToken)
	if !ok {
		return false
	}
	var primary windows.Token
	const access = windows.TOKEN_QUERY | windows.TOKEN_DUPLICATE | windows.TOKEN_ASSIGN_PRIMARY
	if windows.DuplicateTokenEx(shellToken, access, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary) != nil {
		return false
	}
	defer primary.Close()

	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil || programFiles == "" {
		return false
	}
	directory := filepath.Join(programFiles, "NEXUS Native", "native")
	exe, err := windows.UTF16PtrFromString(filepath.Join(directory, "NEXUS-Desktop.exe"))
	if err != nil {
		return false
	}
	cwd, err := windows.UTF16PtrFromString(directory)
	if err != nil {
		return false
	}
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	var env *uint16
	if windows.CreateEnvironmentBlock(&env, primary, false) != nil {
		return false
	}
	defer windows.DestroyEnvironmentBlock(env)

	var child windows.ProcessInformation
	start := windows.StartupInfo{Desktop: desktop}
	start.Cb = uint32(unsafe.Sizeof(start))
	result, _, _ = createWithToken.Call(uintptr(primary), 0,
		uintptr(unsafe.Pointer(exe)), 0,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED,
		uintptr(unsafe.Pointer(env)), uintptr(unsafe.Pointer(cwd)),
		uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&child)))
	if result == 0 {
		return false
	}
	defer windows.CloseHandle(child.Process)
	defer windows.CloseHandle(child.Thread)
	launched := false
	defer func() {
		if !launched {
			_ = windows.TerminateProcess(child.Process, 1)
		}
	}()

	var childToken windows.Token
	if windows.OpenProcessToken(child.Process, windows.TOKEN_QUERY, &childToken) != nil {
		return false
	}
	defer childToken.Close()
	childUser, ok := ordinaryToken(childToken)
	childSession, sameSession := sessionOf(child.ProcessId)
	if !ok || !sameSession || childSession != session || !user.Equals(childUser) {
		return false
	}
	count, err := windows.ResumeThread(child.Thread)
	launched = err == nil && count == 1
	return launched
}

func main() {
	if len(os.Args) != 1 || !launch() {
		os.Exit(1)
	}
}
