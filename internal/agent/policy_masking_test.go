package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/tool"
)

func TestToolResultMaskingUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "agent-a", "bot-channels")
	dirB := filepath.Join(root, "agent-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "AGENT_A", Value: "agent-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "AGENT_B", Value: "agent-b-private-value-0002"}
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
	ctxA := secrets.WithPolicy(context.Background(), policyA)
	ctxB := secrets.WithPolicy(context.Background(), policyB)

	a := &Agent{}
	raw := "first " + valueA.Value + " second " + valueB.Value
	bodyA, _, _ := a.boundProviderVisibleResultForContext(ctxA, raw, "read_file", "c1")
	if strings.Contains(bodyA, valueA.Value) || !strings.Contains(bodyA, valueB.Value) || !strings.Contains(bodyA, "[secret:AGENT_A]") {
		t.Fatalf("policy A bound result = %q", bodyA)
	}
	bodyB, _, _ := a.boundProviderVisibleResultForContext(ctxB, raw, "read_file", "c2")
	if strings.Contains(bodyB, valueB.Value) || !strings.Contains(bodyB, valueA.Value) || !strings.Contains(bodyB, "[secret:AGENT_B]") {
		t.Fatalf("policy B bound result = %q", bodyB)
	}
	legacy, _, _ := a.boundProviderVisibleResult(raw, "read_file", "c3")
	if strings.Contains(legacy, valueA.Value) || strings.Contains(legacy, valueB.Value) {
		t.Fatalf("legacy bound result = %q", legacy)
	}

	plan := func(id string) *toolCallPlan {
		return &toolCallPlan{call: provider.ToolCall{ID: id, Name: "use_capability", Arguments: "{}"}}
	}
	resolved := tool.ResolvedCall{ProxyAction: "inspect", SkipExecute: true, ReadOnly: true, Result: raw}
	outA := a.resolvedSkipOutcomeForContext(ctxA, plan("r1"), resolved)
	if strings.Contains(outA.output, valueA.Value) || !strings.Contains(outA.output, valueB.Value) {
		t.Fatalf("policy A resolved skip = %q", outA.output)
	}
	outB := a.resolvedSkipOutcomeForContext(ctxB, plan("r2"), resolved)
	if strings.Contains(outB.output, valueB.Value) || !strings.Contains(outB.output, valueA.Value) {
		t.Fatalf("policy B resolved skip = %q", outB.output)
	}
}
