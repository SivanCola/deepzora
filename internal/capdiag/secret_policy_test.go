package capdiag

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestCollectMasksOnlyInstanceSecretValues(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	deepzoraHome := t.TempDir()
	secretRoot := t.TempDir()
	dirA := filepath.Join(secretRoot, "instance-a", "bot-channels")
	dirB := filepath.Join(secretRoot, "instance-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "INSTANCE_A", Value: "capdiag-instance-a-private-value"}
	valueB := secrets.Labeled{Label: "INSTANCE_B", Value: "capdiag-instance-b-private-value"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })

	policy := secrets.NewPolicy(false, false, nil)
	policy.AddHostSecretPaths(dirA)
	host := plugin.NewHostWithProfile(plugin.HostProfileCore)
	host.RecordFailure(plugin.Spec{Name: "secret-server"}, fmt.Errorf("transport failed with %s and sibling %s", valueA.Value, valueB.Value))

	report := Collect(Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: deepzoraHome,
		RuntimeHost: host, SecretPolicy: policy,
	})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, valueA.Value) {
		t.Fatalf("capability diagnostics leaked instance secret: %s", text)
	}
	if !strings.Contains(text, secrets.Mark(valueA.Label)) {
		t.Fatalf("capability diagnostics missing instance mark %q: %s", secrets.Mark(valueA.Label), text)
	}
	if !strings.Contains(text, valueB.Value) {
		t.Fatalf("capability diagnostics masked sibling instance value: %s", text)
	}
}
