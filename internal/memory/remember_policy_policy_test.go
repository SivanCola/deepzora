package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestAssessRememberWriteWithPolicyRejectsInstanceSecrets(t *testing.T) {
	store := Store{Dir: t.TempDir()}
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
	valueA := secrets.Labeled{Label: "MEM_A", Value: "memory-instance-a-private-value"}
	valueB := secrets.Labeled{Label: "MEM_B", Value: "memory-instance-b-private-value"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)

	own, err := json.Marshal(map[string]any{
		"name": "release-target", "description": "Release target for this project",
		"type": "project", "body": "Use " + valueA.Value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := AssessRememberWriteWithPolicy(store, own, policyA); got.AutoAllow || !strings.Contains(got.Reason, "sensitive") {
		t.Fatalf("own instance secret assessment = %+v, want sensitive rejection", got)
	}

	sibling, err := json.Marshal(map[string]any{
		"name": "release-target", "description": "Release target for this project",
		"type": "project", "body": "Use " + valueB.Value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := AssessRememberWriteWithPolicy(store, sibling, policyA); !got.AutoAllow {
		t.Fatalf("sibling instance value assessment = %+v, want auto allow", got)
	}
}
