package service

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func TestComposerBaselineLiveRuntimeIgnoresAssistantOutputAndCatchesUserHistory(t *testing.T) {
	a, ref := lifecycleFixture(t)
	t.Cleanup(func() { _ = a.sessionUIStore().Close() })
	runtime, release := reopenLifecycleFixture(t, a, ref)
	closed := false
	defer func() {
		if !closed {
			release()
		}
	}()

	initial, err := a.GetSessionComposerState(ref)
	if err != nil {
		t.Fatal(err)
	}
	draft := `{"text":"draft survives model output"}`
	saved, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: initial.Revision, ContentVersion: 1, ContentJSON: draft,
	})
	if err != nil || saved.ContentJSON != draft {
		t.Fatalf("initial save = %+v %v", saved, err)
	}
	appendSessionTestMessage(t, runtime, "assistant-output", provider.Message{
		ID: "assistant-output", Role: provider.RoleAssistant, Content: "model reply",
	})
	afterAssistant, err := a.GetSessionComposerState(ref)
	if err != nil || afterAssistant.HistoryChanged || afterAssistant.Baseline != saved.Baseline {
		t.Fatalf("assistant output invalidated draft: %+v %v", afterAssistant, err)
	}
	nextDraft := `{"text":"updated after model output"}`
	updated, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: afterAssistant.Revision, ContentVersion: 1, ContentJSON: nextDraft,
	})
	if err != nil || updated.ContentJSON != nextDraft {
		t.Fatalf("save after model output = %+v %v", updated, err)
	}
	appendSessionTestMessage(t, runtime, "new-user-turn", provider.Message{
		ID: "new-user-turn", Role: provider.RoleUser, Content: "new user input",
	})
	conflict, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: updated.Revision, ContentVersion: 1, ContentJSON: `{"text":"must wait"}`,
	})
	if err != nil || !conflict.HistoryChanged || conflict.ContentJSON != nextDraft || conflict.Revision != updated.Revision {
		t.Fatalf("user history was not protected: %+v %v", conflict, err)
	}
	acknowledged, err := a.SaveSessionComposerState(SessionComposerSaveRequest{
		Ref: ref, ExpectedRevision: updated.Revision, ContentVersion: 1,
		ContentJSON: `{"text":"confirmed after history change"}`, AcknowledgeHistory: true,
	})
	if err != nil || acknowledged.HistoryChanged || acknowledged.Baseline == updated.Baseline {
		t.Fatalf("acknowledged save = %+v %v", acknowledged, err)
	}
	closed = true
	release()
	cold, err := a.GetSessionComposerState(ref)
	if err != nil || cold.HistoryChanged || cold.Baseline != acknowledged.Baseline {
		t.Fatalf("cold baseline diverged: %+v %v", cold, err)
	}
}
