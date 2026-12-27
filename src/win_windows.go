package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32       = syscall.NewLazyDLL("user32.dll")
	messageBox   = user32.NewProc("MessageBoxW")
	enumWindows  = user32.NewProc("EnumWindows")
	getText      = user32.NewProc("GetWindowTextW")
	isVisible    = user32.NewProc("IsWindowVisible")
	isIconic     = user32.NewProc("IsIconic")
	showWindow   = user32.NewProc("ShowWindow")
	setForegound = user32.NewProc("SetForegroundWindow")
)

func alertBox(title, msg string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(msg)
	const icon, front = 0x30, 0x10000 | 0x40000
	messageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), icon|front)
}

func findBrowser() string {
	if v := os.Getenv("SOCCERCAST_BROWSER"); v != "" {
		return v
	}
	roots := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramW6432"), os.Getenv("LocalAppData")}
	for _, name := range []string{`Google\Chrome\Application\chrome.exe`, `Microsoft\Edge\Application\msedge.exe`} {
		for _, r := range roots {
			if r == "" {
				continue
			}
			p := filepath.Join(r, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

// 이미 떠 있는 조작판 창을 앞으로 가져온다
func focusWindow(title string) bool {
	found := uintptr(0)
	cb := syscall.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := isVisible.Call(h); v == 0 {
			return 1
		}
		var buf [256]uint16
		n, _, _ := getText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 && strings.Contains(syscall.UTF16ToString(buf[:]), title) {
			found = h
			return 0
		}
		return 1
	})
	enumWindows.Call(cb, 0)
	if found == 0 {
		return false
	}
	if v, _, _ := isIconic.Call(found); v != 0 {
		showWindow.Call(found, 9)
	}
	setForegound.Call(found)
	return true
}
