package control

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/session"
)

func TestWriteColdSessionDiagnosticsMasksOnlyInstanceSecrets(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "cold-cache")
	dirB := filepath.Join(root, "instance-b", "cold-cache")
	for _, dir := range []string{dirA, dirB} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secretA := "cold-diagnostics-instance-a-value-0192837465"
	secretB := "cold-diagnostics-instance-b-value-5647382910"
	valueA := secrets.Labeled{Label: "COLD_A", Value: secretA}
	valueB := secrets.Labeled{Label: "COLD_B", Value: secretB}
	keyA := "cold-a:" + dirA
	keyB := "cold-b:" + dirB
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)

	service, err := session.NewService("local", session.NewFilesystemPersistence(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := service.Create(context.Background(), session.CreateOptions{SessionID: "cold-policy"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"message": map[string]any{
		"id": "m1", "role": "user", "content": "persisted " + secretA,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Session().AppendBatch(context.Background(), "turn", []session.Event{{Kind: "message/complete", Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Session().Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	ref := runtime.Ref()
	if err := service.CloseAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.Query().CaptureDiagnosticSnapshot(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	// Register the instance values only after the raw commit is durable, so the
	// cold export itself (not session append masking) must apply the policy.
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	var out bytes.Buffer
	ctx := secrets.WithPolicy(context.Background(), policyA)
	if err := WriteColdSessionDiagnostics(ctx, &out, service.Query(), snapshot, GoalDiagnosticMetadata{}, map[string]any{
		"probe":   "extra " + secretA,
		"sibling": "extra " + secretB,
	}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, secretA) {
		t.Fatalf("cold diagnostics leaked instance A secret: %s", text)
	}
	if !strings.Contains(text, "[redacted]") && !strings.Contains(text, "[secret:") {
		t.Fatalf("cold diagnostics did not mark the masked instance A secret: %s", text)
	}
	if !strings.Contains(text, secretB) {
		t.Fatal("cold diagnostics masked another instance's secret")
	}
	if !json.Valid(out.Bytes()) {
		t.Fatalf("cold diagnostics produced invalid JSON: %s", text)
	}
}
