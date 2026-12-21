package acp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestACPStatusTextUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "ACP_A", Value: "acp-instance-a-private-value"}
	valueB := secrets.Labeled{Label: "ACP_B", Value: "acp-instance-b-private-value"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policy := secrets.NewPolicy(false, false, nil)
	policy.AddHostSecretPaths(dirA)

	raw := fmt.Sprintf("provider failed with %s and sibling %s", valueA.Value, valueB.Value)
	summary := fmt.Sprintf("summary %s sibling %s", valueA.Value, valueB.Value)
	telemetry := newStatusTelemetryWithPolicy(policy)
	telemetry.beginTurn()
	telemetry.finishTurn(fmt.Errorf("%s", raw), false, "running", summary)
	snapshot := telemetry.snapshot()
	assertInstancePolicyMasked(t, snapshot.turnOutcome.Reason, valueA, valueB)
	assertInstancePolicyMasked(t, snapshot.finalReadiness.Summary, valueA, valueB)

	persisted := telemetry.persisted()
	assertInstancePolicyMasked(t, persisted.TurnOutcome.Reason, valueA, valueB)
	assertInstancePolicyMasked(t, persisted.FinalReadiness.Summary, valueA, valueB)

	restored := restoreStatusTelemetryWithPolicy(&persistedStatusTelemetry{
		TurnOutcome: DeepzoraTurnOutcome{Kind: "error", Reason: raw},
		FinalReadiness: DeepzoraFinalReadiness{
			Summary: summary,
			Risks:   []string{raw},
		},
	}, policy)
	restoredSnapshot := restored.snapshot()
	assertInstancePolicyMasked(t, restoredSnapshot.turnOutcome.Reason, valueA, valueB)
	assertInstancePolicyMasked(t, restoredSnapshot.finalReadiness.Summary, valueA, valueB)
	if len(restoredSnapshot.finalReadiness.Risks) != 1 {
		t.Fatalf("restored risks = %+v", restoredSnapshot.finalReadiness.Risks)
	}
	assertInstancePolicyMasked(t, restoredSnapshot.finalReadiness.Risks[0], valueA, valueB)

	_, _, err := promptStopReasonWithPolicy(fmt.Errorf("%s", raw), false, "session-1", policy)
	if err == nil {
		t.Fatal("promptStopReasonWithPolicy returned nil error")
	}
	assertInstancePolicyMasked(t, err.Error(), valueA, valueB)

	goalRuntime := acpGoalRuntime(control.GoalRuntimeView{
		TurnsUsed: 3, LastReason: raw, StopCause: summary,
	}, policy)
	if goalRuntime.TurnsUsed != 3 {
		t.Fatalf("goal runtime counter = %d, want 3", goalRuntime.TurnsUsed)
	}
	assertInstancePolicyMasked(t, goalRuntime.LastReason, valueA, valueB)
	assertInstancePolicyMasked(t, goalRuntime.StopCause, valueA, valueB)
}

func assertInstancePolicyMasked(t *testing.T, text string, own, sibling secrets.Labeled) {
	t.Helper()
	if strings.Contains(text, own.Value) {
		t.Fatalf("text leaked own instance secret %q: %s", own.Value, text)
	}
	if !strings.Contains(text, secrets.Mark(own.Label)) {
		t.Fatalf("text missing own instance mark %q: %s", secrets.Mark(own.Label), text)
	}
	if !strings.Contains(text, sibling.Value) {
		t.Fatalf("text masked sibling instance value %q: %s", sibling.Value, text)
	}
}
