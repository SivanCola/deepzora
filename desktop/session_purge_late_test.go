package service

import (
	"errors"
	"testing"

	"github.com/SivanCola/deepzora/internal/session"
)

func TestPurgeStopsStaleFirstComposerWrite(t *testing.T) {
	a, ref := lifecycleFixture(t)
	late := SessionComposerState{Ref: ref, Revision: "0", ContentVersion: 1, ContentJSON: `{"text":"late writer"}`, SubmissionID: "late", SubmissionRequest: `{"text":"late writer"}`}
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if err := a.PurgeCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if _, err := a.saveComposerSettlement(late, late); !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("stale save result: %v", err)
	}
	for _, kind := range []string{"submission", "composer"} {
		rows, err := a.sessionUIStore().List(t.Context(), kind)
		if err != nil || len(rows) != 0 {
			t.Errorf("resurrected %s row count=%d err=%v", kind, len(rows), err)
		}
	}
}
