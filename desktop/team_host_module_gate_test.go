package service

import (
	"testing"
)

func TestStartTeamHostDoesNotSpawnWorkerOrHostWhenModuleDisabled(t *testing.T) {
	isolateDesktopUserDirs(t)
	a := NewApp()
	a.ctx = t.Context()
	installNoopRuntimeEvents(a)

	a.startTeamHost()

	a.teamState.mu.Lock()
	host, cancel, done, reviews := a.teamState.host, a.teamState.cancel, a.teamState.done, a.teamState.reviews
	a.teamState.mu.Unlock()
	if host != nil || cancel != nil || done != nil || reviews != nil {
		t.Fatalf("disabled Team module spawned background state: host=%v cancelSet=%t doneSet=%t reviews=%v", host != nil, cancel != nil, done != nil, reviews != nil)
	}
}
