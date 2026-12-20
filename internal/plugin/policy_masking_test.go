package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestStdioTransportStderrMaskingUsesSpecSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "mcp-a", "bot-channels")
	dirB := filepath.Join(root, "mcp-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "MCP_A", Value: "mcp-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "MCP_B", Value: "mcp-b-private-value-0002"}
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
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	run := func(policy *secrets.Policy) string {
		spec := Spec{
			Name:         "policy-stderr",
			Command:      exe,
			Args:         []string{"-test.run=TestHelperProcess", "--"},
			Env:          map[string]string{"GO_WANT_HELPER_PROCESS": "1", "GO_WANT_HELPER_STARTUP_STDERR": valueA.Value + " " + valueB.Value},
			SecretPolicy: policy,
		}
		tr, err := newStdioTransport(context.Background(), spec)
		if err != nil {
			t.Fatalf("newStdioTransport: %v", err)
		}
		tr.close()
		return tr.stderr.String()
	}
	gotA := run(policyA)
	if strings.Contains(gotA, valueA.Value) || !strings.Contains(gotA, valueB.Value) || !strings.Contains(gotA, "[secret:MCP_A]") {
		t.Fatalf("policy A stderr = %q", gotA)
	}
	gotB := run(policyB)
	if strings.Contains(gotB, valueB.Value) || !strings.Contains(gotB, valueA.Value) || !strings.Contains(gotB, "[secret:MCP_B]") {
		t.Fatalf("policy B stderr = %q", gotB)
	}
	gotLegacy := run(nil)
	if strings.Contains(gotLegacy, valueA.Value) || strings.Contains(gotLegacy, valueB.Value) {
		t.Fatalf("legacy stderr = %q", gotLegacy)
	}
}

func TestStartupFailureUsesSpecSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "mcp-fail-a", "bot-channels")
	dirB := filepath.Join(root, "mcp-fail-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "MCP_FAIL_A", Value: "alphainstancesecretvalue"}
	valueB := secrets.Labeled{Label: "MCP_FAIL_B", Value: "betainstancesecretvalue"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	cause := errors.New("initialize rejected " + valueA.Value + " " + valueB.Value)
	err := newStartupFailure("initialize", time.Now(), "stderr "+valueA.Value+" "+valueB.Value, policyA, cause)
	if err == nil {
		t.Fatal("newStartupFailure returned nil")
	}
	message := err.Error()
	if strings.Contains(message, valueA.Value) || !strings.Contains(message, valueB.Value) {
		t.Fatalf("policy-scoped startup failure message = %q", message)
	}
	if !strings.Contains(message, "[secret:MCP_FAIL_A]") {
		t.Fatalf("startup failure missing policy mask marker: %q", message)
	}
	var failure *startupFailure
	if !errors.As(err, &failure) || failure.Policy != policyA {
		t.Fatalf("startup failure did not retain instance policy: %+v", failure)
	}
	if !errors.Is(err, cause) {
		t.Fatal("startup failure lost cause identity")
	}
}
