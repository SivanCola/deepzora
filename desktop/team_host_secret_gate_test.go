package service

import (
	"errors"
	"testing"
)

func TestLocalTeamHostDoesNotProbeSecretsOrCreateHostWhenModuleDisabled(t *testing.T) {
	isolateDesktopUserDirs(t)
	a := NewApp()
	a.ctx = t.Context()
	installNoopRuntimeEvents(a)

	if _, err := a.localTeamHost(); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("localTeamHost error = %v, want ErrDesktopModuleDisabled", err)
	}
	a.teamState.mu.Lock()
	host, release := a.teamState.host, a.teamState.releaseMasking
	a.teamState.mu.Unlock()
	if host != nil || release != nil {
		t.Fatalf("disabled Team module initialized host or secret masking: host=%v masking=%t", host != nil, release != nil)
	}
}
