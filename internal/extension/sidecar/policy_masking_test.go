package sidecar

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

type bufferWriteCloser struct{ *bytes.Buffer }

func (bufferWriteCloser) Close() error { return nil }

func TestNewClientOutboundProjectionUsesSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "sidecar-a", "bot-channels")
	dirB := filepath.Join(root, "sidecar-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "SIDECAR_A", Value: "sidecar-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "SIDECAR_B", Value: "sidecar-b-private-value-0002"}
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

	run := func(policy *secrets.Policy) string {
		var buf bytes.Buffer
		p := &process{pluginID: "fixture", stdin: bufferWriteCloser{&buf}, stdout: io.NopCloser(strings.NewReader(""))}
		c := newClient(p, ClientOptions{SecretPolicy: policy})
		if err := c.conn.Notify("extension/test", map[string]string{"text": valueA.Value + " " + valueB.Value}); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	outA := run(policyA)
	if strings.Contains(outA, valueA.Value) || !strings.Contains(outA, valueB.Value) || !strings.Contains(outA, "[secret:SIDECAR_A]") {
		t.Fatalf("policy A outbound = %s", outA)
	}
	outB := run(policyB)
	if strings.Contains(outB, valueB.Value) || !strings.Contains(outB, valueA.Value) || !strings.Contains(outB, "[secret:SIDECAR_B]") {
		t.Fatalf("policy B outbound = %s", outB)
	}
	outLegacy := run(nil)
	if strings.Contains(outLegacy, valueA.Value) || strings.Contains(outLegacy, valueB.Value) {
		t.Fatalf("legacy outbound = %s", outLegacy)
	}
}
