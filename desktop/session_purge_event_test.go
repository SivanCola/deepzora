package service

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestPurgeCommandNotifiesDraftOwnersAfterCommit(t *testing.T) {
	a, ref := lifecycleFixture(t)
	delivered := make(chan SessionTargetChangeEvent, 2)
	a.runtimeEvents.emit = func(_ context.Context, name string, values ...any) {
		if name == "session_deleted" && len(values) == 1 {
			if event, ok := values[0].(SessionTargetChangeEvent); ok {
				delivered <- event
			}
		}
	}
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	req := lifecycleRequest(t, a, ref, "purge-input-owners", "purge")
	result, err := a.ApplySessionLifecycle(req)
	if err != nil || !result.Committed {
		t.Fatal(err)
	}
	if !slices.Contains(hostEventNames, "session_deleted") {
		t.Fatal("session deletion absent from host event contract")
	}
	select {
	case event := <-delivered:
		if event.TargetKey != "ref:local:"+ref.SessionID || event.OperationID != req.OperationID {
			t.Fatalf("wrong deletion target: %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("batch purge left renderer without deletion notification")
	}
}
