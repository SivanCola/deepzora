package control

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/memory"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestLowRiskRememberUsesControllerSecretPolicy(t *testing.T) {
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
	valueA := secrets.Labeled{Label: "CTRL_MEM_A", Value: "control-memory-instance-a-private"}
	valueB := secrets.Labeled{Label: "CTRL_MEM_B", Value: "control-memory-instance-b-private"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)

	c := newOwnedTestController(t, Options{
		Memory:       &memory.Set{Store: memory.Store{Dir: t.TempDir()}},
		SecretPolicy: policyA,
	})
	own, err := json.Marshal(map[string]any{
		"name": "release-target", "description": "Release target for this project",
		"type": "project", "body": "Use " + valueA.Value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.allowLowRiskRemember(own) {
		t.Fatal("controller auto-allowed a memory containing its own instance secret")
	}
	sibling, err := json.Marshal(map[string]any{
		"name": "release-target", "description": "Release target for this project",
		"type": "project", "body": "Use " + valueB.Value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !c.allowLowRiskRemember(sibling) {
		t.Fatal("controller blocked a memory containing only a sibling instance value")
	}
}
