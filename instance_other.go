//go:build !windows

package main

import "NeoBox/backend/service"

func closeInstanceHandle(h uintptr) {
	if service.IsValidInstanceHandle(h) {
		service.ReleaseSingleInstanceMutex()
	}
}

func bringExistingInstanceToForeground() {}
