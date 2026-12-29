//go:build windows

package main

import (
	"NeoBox/backend/service"
	syswindows "golang.org/x/sys/windows"
)

func closeInstanceHandle(h uintptr) {
	if h != 0 {
		_ = syswindows.CloseHandle(syswindows.Handle(h))
	}
}

func bringExistingInstanceToForeground() {
	user32 := syswindows.NewLazySystemDLL("user32.dll")
	procShowWindow := user32.NewProc("ShowWindow")
	procSetForegroundWindow := user32.NewProc("SetForegroundWindow")
	procIsIconic := user32.NewProc("IsIconic")

	hwnd := service.FindMainWindow()
	if hwnd != 0 {
		isMinimized, _, _ := procIsIconic.Call(hwnd)
		if isMinimized != 0 {
			_, _, _ = procShowWindow.Call(hwnd, 9)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, 5)
		}
		_, _, _ = procSetForegroundWindow.Call(hwnd)
	}
}
