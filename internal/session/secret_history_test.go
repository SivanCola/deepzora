package session

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryFirstSecretHitCreatesNewContentIdentityAndMasksEscapedValues(t *testing.T) {
	root := t.TempDir()
	store := contentStoreForSessionDir(root)
	value := "history-private-value-3581"
	body := json.RawMessage(`{"content":"history-private-value-3581","seq":3581}`)
	ref, err := store.Put(t.Context(), bytes.NewReader(body), sessioncontent.Metadata{MediaType: "application/json"})
	if err != nil {
		t.Fatal(err)
	}
	prior, err := projectHistoryContent(t.Context(), root, ref)
	if err != nil || prior != ref {
		t.Fatalf("clean content changed: %+v %v", prior, err)
	}
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "HISTORY", Value: value}} })
	projected, err := projectHistoryContent(t.Context(), root, ref)
	if err != nil || projected.Digest == ref.Digest {
		t.Fatalf("new secret reused unmasked content identity: %+v %v", projected, err)
	}
	masked, err := store.ReadRange(t.Context(), projected, 0, projected.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(masked), value) || !strings.Contains(string(masked), "[secret:HISTORY]") || !strings.Contains(string(masked), `"seq":3581`) {
		t.Fatalf("history projection: %s", masked)
	}
	original, err := store.ReadRange(t.Context(), ref, 0, ref.Bytes)
	if err != nil || !bytes.Equal(original, body) {
		t.Fatal("history masking rewrote the original immutable object")
	}
}

func TestLegacyHistoryAndSearchMaskFirstRegistrationWithoutRewritingLogs(t *testing.T) {
	service, err := NewService("local", NewFilesystemPersistence(filepath.Join(t.TempDir(), "sessions")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.CloseAll(context.Background()) })
	runtime, err := service.Create(t.Context(), CreateOptions{SessionID: "first-secret"})
	if err != nil {
		t.Fatal(err)
	}
	value := "legacy-history-private-915073"
	raw, _ := json.Marshal(map[string]any{"message": provider.Message{ID: "first-user", Role: provider.RoleUser, Content: "findable " + value}})
	if _, err := runtime.Session().Append(t.Context(), Batch{OperationID: "before-registration", Events: []Event{{Kind: "message/complete", Payload: raw}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Session().Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	query, ref := service.Query(), runtime.Ref()
	// Build indexes while the value is not yet registered: first-hit reads
	// must protect old derived previews as well as new writes.
	searchHistoryReady(t, query, ref, "findable", "", 10)
	windowReady(t, query, ref, HistoryWindowRequest{Anchor: "newest"})
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "LEGACY", Value: value}} })
	t.Cleanup(func() { secrets.UnwatchValues(t.Name()) })
	messages, err := query.History(t.Context(), ref)
	if err != nil || len(messages) != 1 || strings.Contains(messages[0].Content, value) {
		t.Fatalf("legacy history: %+v %v", messages, err)
	}
	page := searchHistoryReady(t, query, ref, "findable", "", 10)
	if len(page.Hits) != 1 || strings.Contains(page.Hits[0].Preview, value) {
		t.Fatalf("search preview leaked: %+v", page)
	}
	outline, err := query.ReadHistoryOutline(t.Context(), ref, HistoryOutlineRequest{})
	if err != nil || len(outline.Entries) != 1 || strings.Contains(outline.Entries[0].Prompt, value) {
		t.Fatalf("outline leaked: %+v %v", outline, err)
	}
}

func TestQueryHistoryUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	service, err := NewService("local", NewFilesystemPersistence(filepath.Join(root, "sessions")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.CloseAll(context.Background()) })
	runtime, err := service.Create(t.Context(), CreateOptions{SessionID: "policy-history"})
	if err != nil {
		t.Fatal(err)
	}
	valueA := secrets.Labeled{Label: "HISTORY_A", Value: "alphahistorysecretvalue"}
	valueB := secrets.Labeled{Label: "HISTORY_B", Value: "betahistorysecretvalue"}
	raw, _ := json.Marshal(map[string]any{"message": provider.Message{ID: "policy-user", Role: provider.RoleUser, Content: valueA.Value + " " + valueB.Value}})
	if _, err := runtime.Session().Append(t.Context(), Batch{OperationID: "policy-history-write", Events: []Event{{Kind: "message/complete", Payload: raw}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Session().Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "team")
	for _, dir := range []string{dirA, dirB} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := secrets.NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	historyA, err := service.Query().History(secrets.WithPolicy(context.Background(), policyA), runtime.Ref())
	if err != nil || len(historyA) != 1 || strings.Contains(historyA[0].Content, valueA.Value) || !strings.Contains(historyA[0].Content, valueB.Value) {
		t.Fatalf("policy A history = %+v %v", historyA, err)
	}
	historyB, err := service.Query().History(secrets.WithPolicy(context.Background(), policyB), runtime.Ref())
	if err != nil || len(historyB) != 1 || strings.Contains(historyB[0].Content, valueB.Value) || !strings.Contains(historyB[0].Content, valueA.Value) {
		t.Fatalf("policy B history = %+v %v", historyB, err)
	}
	legacy, err := service.Query().History(context.Background(), runtime.Ref())
	if err != nil || len(legacy) != 1 || strings.Contains(legacy[0].Content, valueA.Value) || strings.Contains(legacy[0].Content, valueB.Value) {
		t.Fatalf("legacy history = %+v %v", legacy, err)
	}
}
