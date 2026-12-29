package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"NeoBox/backend/service"
)

func needsElevationFromSettings(userDataDir string) bool {
	data, err := os.ReadFile(filepath.Join(userDataDir, "settings.json"))
	if err != nil {
		return false
	}
	var settings struct {
		TunMode    bool `json:"tunMode"`
		KillSwitch bool `json:"killSwitch"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return false
	}
	return settings.TunMode || settings.KillSwitch
}

func relaunchElevatedIfNeeded(userDataDir string, mutexHandle uintptr) (uintptr, bool, bool) {
	return relaunchElevatedWith(
		userDataDir,
		mutexHandle,
		service.IsElevated,
		closeInstanceHandle,
		service.RelaunchElevated,
		service.AcquireSingleInstanceMutex,
	)
}

func relaunchElevatedWith(
	userDataDir string,
	mutexHandle uintptr,
	isElevated func() bool,
	closeHandle func(uintptr),
	relaunch func() error,
	acquireMutex func() (uintptr, bool),
) (uintptr, bool, bool) {
	if isElevated() || !needsElevationFromSettings(userDataDir) {
		return mutexHandle, false, false
	}

	if service.IsValidInstanceHandle(mutexHandle) {
		closeHandle(mutexHandle)
	}

	if err := relaunch(); err != nil {
		fmt.Fprintf(os.Stderr, "Elevation declined or unavailable, continuing unelevated: %v\n", err)
		h, already := acquireMutex()
		return h, false, already
	}
	return service.InvalidInstanceHandle, true, false
}
