package jobs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestJobOutputMaskingUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "jobs-a", "bot-channels")
	dirB := filepath.Join(root, "jobs-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "JOB_A", Value: "job-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "JOB_B", Value: "job-b-private-value-0002"}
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

	run := func(name string, policy *secrets.Policy) string {
		sessionDir := filepath.Join(root, name+".jsonl")
		m := NewManager(event.Discard, WithSecretPolicy(policy))
		defer m.Close()
		m.BindSession("session", sessionDir)
		job := m.StartForSession("session", "bash", "policy", func(ctx context.Context, out io.Writer) (string, error) {
			if got := secrets.PolicyFromContext(ctx); got != policy {
				t.Errorf("job context policy = %v, want %v", got, policy)
			}
			_, _ = io.WriteString(out, "stream "+valueA.Value[:6])
			_, _ = io.WriteString(out, valueA.Value[6:]+" "+valueB.Value+"\n")
			return "result " + valueA.Value + " " + valueB.Value, nil
		})
		<-job.done
		res := m.WaitForSession(context.Background(), "session", []string{job.ID}, 1)
		if len(res) != 1 {
			t.Fatalf("wait result = %+v", res)
		}
		return res[0].Output
	}
	outA := run("a", policyA)
	if strings.Contains(outA, valueA.Value) || !strings.Contains(outA, valueB.Value) || !strings.Contains(outA, "[secret:JOB_A]") {
		t.Fatalf("policy A job output = %q", outA)
	}
	outB := run("b", policyB)
	if strings.Contains(outB, valueB.Value) || !strings.Contains(outB, valueA.Value) || !strings.Contains(outB, "[secret:JOB_B]") {
		t.Fatalf("policy B job output = %q", outB)
	}
	outLegacy := run("legacy", nil)
	if strings.Contains(outLegacy, valueA.Value) || strings.Contains(outLegacy, valueB.Value) {
		t.Fatalf("legacy job output = %q", outLegacy)
	}
}
