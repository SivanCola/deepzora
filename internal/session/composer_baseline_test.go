package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func composerBaselineMessageEvent(kind string, message provider.Message) Event {
	payload, _ := json.Marshal(map[string]any{"message": message})
	return Event{Kind: kind, Payload: payload}
}

func legacyComposerBaselineDigest(t *testing.T, projection Projection) string {
	t.Helper()
	payload, err := json.Marshal(projection.Submissions)
	if err != nil {
		t.Fatal(err)
	}
	var receipts map[string]json.RawMessage
	if err := json.Unmarshal(payload, &receipts); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(receipts))
	for key := range receipts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	users := []json.RawMessage{}
	for _, message := range projection.Messages {
		if message.Role != "user" {
			continue
		}
		encoded, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		users = append(users, encoded)
	}
	encoded, err := json.Marshal(struct {
		Receipts []string
		Users    []json.RawMessage
	}{keys, users})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func TestComposerBaselineReusesLiveDigestAndInvalidatesHistoryChanges(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	service, err := NewService("local", NewFilesystemPersistence(root))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.CloseAll(context.Background()) })
	runtime, err := service.Create(t.Context(), CreateOptions{SessionID: "baseline-memo"})
	if err != nil {
		t.Fatal(err)
	}
	ref := runtime.Ref()
	target := runtime.Session()
	appendAndFlush := func(batch Batch) {
		t.Helper()
		if _, err := target.Append(t.Context(), batch); err != nil {
			t.Fatal(err)
		}
		if _, err := target.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	current := func() string {
		t.Helper()
		digest, err := service.Query().ComposerBaseline(t.Context(), ref)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	initial := current()
	sequence := target.EventSequence()
	target.mu.Lock()
	if !target.composerBaselineCache.memo.valid || target.composerBaselineCache.memo.digest != initial ||
		target.composerBaselineCache.memo.sequence != sequence {
		t.Fatalf("baseline memo = %+v sequence=%d", target.composerBaselineCache.memo, sequence)
	}
	version := target.composerBaselineCache.version
	target.mu.Unlock()

	appendAndFlush(Batch{
		OperationID: "assistant-reply",
		Events:      []Event{composerBaselineMessageEvent("message/complete", provider.Message{ID: "answer", Role: provider.RoleAssistant, Content: "reply"})},
	})
	if got := current(); got != initial {
		t.Fatalf("assistant output changed baseline: %s != %s", got, initial)
	}
	advanced := target.EventSequence()
	target.mu.Lock()
	if target.composerBaselineCache.version != version || target.composerBaselineCache.memo.sequence != advanced {
		t.Fatalf("assistant output invalidated memo: version=%d/%d memo=%+v sequence=%d", target.composerBaselineCache.version, version, target.composerBaselineCache.memo, advanced)
	}
	target.mu.Unlock()

	appendAndFlush(Batch{
		OperationID: "user-turn",
		Events: []Event{composerBaselineMessageEvent("message/complete", provider.Message{
			ID: "question", Role: provider.RoleUser, Content: "first question",
		})},
	})
	withUser := current()
	if withUser == initial {
		t.Fatal("user history did not change the draft baseline")
	}
	appendAndFlush(Batch{
		OperationID: "edit-user",
		Events: []Event{composerBaselineMessageEvent("message/upsert", provider.Message{
			ID: "question", Role: provider.RoleUser, Content: "edited question",
		})},
	})
	edited := current()
	if edited == withUser {
		t.Fatal("user message edit kept the old baseline")
	}
	appendAndFlush(Batch{
		OperationID: "retract-user",
		Events:      []Event{{Kind: "message/retract", Required: true, Payload: json.RawMessage(`{"messageIds":["question"]}`)}},
	})
	retracted := current()
	if retracted == edited {
		t.Fatal("retracting a user message kept the old baseline")
	}

	messages, err := json.Marshal(map[string]any{
		"messages": []provider.Message{{ID: "imported", Role: provider.RoleUser, Content: "imported history"}},
		"reason":   "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	appendAndFlush(Batch{
		OperationID: "replace-history",
		Events:      []Event{{Kind: "history/replace", Payload: messages}},
	})
	replaced := current()
	if replaced == retracted {
		t.Fatal("history replacement kept the old baseline")
	}

	receipt, err := json.Marshal(SubmissionReceipt{
		SessionID: ref.SessionID, SubmissionID: "accepted-one", Fingerprint: "fingerprint",
		TurnID: "receipt-turn", MessageID: "imported",
	})
	if err != nil {
		t.Fatal(err)
	}
	appendAndFlush(Batch{
		OperationID: "receipt",
		TurnID:      "receipt-turn",
		Events: []Event{{
			Kind: "submission/accepted", Optional: true, Payload: receipt,
		}},
	})
	withReceipt := current()
	if withReceipt == replaced {
		t.Fatal("submission receipt did not change the baseline")
	}

	snapshot := target.Snapshot()
	want, err := composerBaselineDigest(snapshot.Projection)
	if err != nil {
		t.Fatal(err)
	}
	if current() != want {
		t.Fatalf("cached baseline does not match the full projection: %s != %s", current(), want)
	}
	if legacy := legacyComposerBaselineDigest(t, snapshot.Projection); current() != legacy {
		t.Fatalf("baseline changed across the cache refactor: %s != %s", current(), legacy)
	}
}

func TestComposerBaselineColdReadAndForkMatchLiveSessions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	persistence := NewFilesystemPersistence(root)
	service, err := NewService("local", persistence)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := service.Create(t.Context(), CreateOptions{SessionID: "baseline-parent"})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"message": provider.Message{ID: "user-1", Role: provider.RoleUser, Content: "parent input"}})
	if _, err := runtime.Session().Append(t.Context(), Batch{
		OperationID: "parent-user",
		Events:      []Event{{Kind: "message/complete", Payload: payload}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Session().Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	live, err := service.Query().ComposerBaseline(t.Context(), runtime.Ref())
	if err != nil {
		t.Fatal(err)
	}
	child, err := service.Branch(t.Context(), runtime.Ref(), "baseline-child")
	if err != nil {
		t.Fatal(err)
	}
	childBaseline, err := service.Query().ComposerBaseline(t.Context(), child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if childBaseline != live {
		t.Fatalf("fork inherited a different baseline: %s != %s", childBaseline, live)
	}
	childPayload, _ := json.Marshal(map[string]any{"message": provider.Message{ID: "child-user", Role: provider.RoleUser, Content: "child input"}})
	if _, err := child.Session().Append(t.Context(), Batch{
		OperationID: "child-user",
		Events:      []Event{{Kind: "message/complete", Payload: childPayload}},
	}); err != nil {
		t.Fatal(err)
	}
	childChanged, err := service.Query().ComposerBaseline(t.Context(), child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if childChanged == live {
		t.Fatal("child history changed the parent baseline")
	}
	parentAgain, err := service.Query().ComposerBaseline(t.Context(), runtime.Ref())
	if err != nil || parentAgain != live {
		t.Fatalf("parent baseline changed through fork: %q %v", parentAgain, err)
	}
	if err := service.CloseAll(t.Context()); err != nil {
		t.Fatal(err)
	}

	coldService, err := NewService("local", persistence)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = coldService.CloseAll(context.Background()) })
	cold, err := coldService.Query().ComposerBaseline(t.Context(), runtime.Ref())
	if err != nil || cold != live {
		t.Fatalf("cold baseline = %q %v, want %s", cold, err, live)
	}
}

type failedComposerHistory struct{ SessionHandle }

func (failedComposerHistory) Read(context.Context, uint64, int) (EventPage, error) {
	return EventPage{}, ErrDamagedStore
}

func TestComposerBaselineRejectsIncompleteHistory(t *testing.T) {
	for _, handle := range []SessionHandle{failedComposerHistory{}, nil} {
		s := &Session{storageGeneration: "test", next: 2, externalHistory: true, coldHandle: handle}
		if _, err := s.composerBaseline(t.Context()); err == nil || s.composerBaselineCache.memo.valid {
			t.Fatalf("incomplete history accepted or cached: %v, %+v", err, s.composerBaselineCache)
		}
	}
}
