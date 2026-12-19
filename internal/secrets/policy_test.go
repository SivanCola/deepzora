package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstancePoliciesDoNotShareCredentialKeys(t *testing.T) {
	t.Setenv("DEEPZORA_POLICY_TEST_KEY_A", "first")
	t.Setenv("DEEPZORA_POLICY_TEST_KEY_B", "second")
	t.Setenv("DEEPZORA_POLICY_TEST_PLAIN_TOKEN", "plain")
	a := NewPolicy(false, false, []string{"DEEPZORA_POLICY_TEST_KEY_A"})
	b := NewPolicy(true, true, []string{"DEEPZORA_POLICY_TEST_KEY_B"})

	envA := strings.Join(a.ProcessEnv(), "\n")
	if strings.Contains(envA, "DEEPZORA_POLICY_TEST_KEY_A=") {
		t.Fatal("policy A exposed its own credential key")
	}
	if !strings.Contains(envA, "DEEPZORA_POLICY_TEST_KEY_B=second") {
		t.Fatal("policy A stripped another instance's credential key")
	}
	if !strings.Contains(envA, "DEEPZORA_POLICY_TEST_PLAIN_TOKEN=plain") {
		t.Fatal("policy A filtered credential-like keys while filter_subprocess_env is off")
	}

	envB := strings.Join(b.ProcessEnv(), "\n")
	if strings.Contains(envB, "DEEPZORA_POLICY_TEST_KEY_B=") {
		t.Fatal("policy B exposed its own credential key")
	}
	if strings.Contains(envB, "DEEPZORA_POLICY_TEST_PLAIN_TOKEN=") {
		t.Fatal("policy B did not filter credential-like keys while filter_subprocess_env is on")
	}
}

func TestBoundaryErrorForInstancePolicyIgnoresOtherSources(t *testing.T) {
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
	t.Cleanup(func() {
		UnwatchValues(keyA)
		UnwatchValues(keyB)
	})
	WatchValuesChecked(keyA, func() ([]Labeled, error) { return nil, errors.New("unavailable") })
	WatchValuesChecked(keyB, func() ([]Labeled, error) { return nil, nil })
	_ = Masker()

	policyA := NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	if err := BoundaryErrorFor(policyA); err == nil {
		t.Fatal("policy A lost its own failed secret source")
	}
	if err := BoundaryErrorFor(policyB); err != nil {
		t.Fatalf("another instance's failed source blocked policy B: %v", err)
	}
	if err := BoundaryError(); err == nil {
		t.Fatal("legacy process-wide check stopped reporting failed sources")
	}
}

func TestMaskerForPolicyScopesSourceValues(t *testing.T) {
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
	valueA := Labeled{Label: "A_KEY", Value: "policy-a-private-value-0001"}
	valueB := Labeled{Label: "B_KEY", Value: "policy-b-private-value-0002"}
	t.Cleanup(func() {
		UnwatchValues(keyA)
		UnwatchValues(keyB)
		ForgetValues([]Labeled{valueA, valueB})
	})
	WatchValuesChecked(keyA, func() ([]Labeled, error) { return []Labeled{valueA}, nil })
	WatchValuesChecked(keyB, func() ([]Labeled, error) { return []Labeled{valueB}, nil })
	policyA := NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	maskA := MaskerFor(policyA)
	if maskA == nil || maskA.String(valueA.Value) == valueA.Value {
		t.Fatal("policy A did not mask its own source value")
	}
	if maskA.String(valueB.Value) != valueB.Value {
		t.Fatal("policy A masked another instance's source value")
	}
	maskB := MaskerFor(policyB)
	if maskB == nil || maskB.String(valueB.Value) == valueB.Value {
		t.Fatal("policy B did not mask its own source value")
	}
	if maskB.String(valueA.Value) != valueA.Value {
		t.Fatal("policy B masked another instance's source value")
	}
	global := Masker()
	if global == nil || global.String(valueA.Value) == valueA.Value || global.String(valueB.Value) == valueB.Value {
		t.Fatal("legacy process-wide masker lost a registered value")
	}
}

func TestMaskerForPolicyScopesRememberedBotChannelValues(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "bot-channels")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	valueA := Labeled{Label: "BOT_A", Value: "rememberedbotvaluealpha"}
	valueB := Labeled{Label: "BOT_B", Value: "rememberedbotvaluebeta"}
	t.Cleanup(func() { ForgetValues([]Labeled{valueA, valueB}) })
	RememberBotChannelValues(dirA, []Labeled{valueA})
	RememberBotChannelValues(dirB, []Labeled{valueB})
	policyA := NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	maskA := MaskerFor(policyA)
	if maskA == nil || maskA.String(valueA.Value) == valueA.Value {
		t.Fatal("policy A did not mask its remembered Bot credential")
	}
	if maskA.String(valueB.Value) != valueB.Value {
		t.Fatal("policy A masked another instance's remembered Bot credential")
	}
	maskB := MaskerFor(policyB)
	if maskB == nil || maskB.String(valueB.Value) == valueB.Value {
		t.Fatal("policy B did not mask its remembered Bot credential")
	}
	if maskB.String(valueA.Value) != valueA.Value {
		t.Fatal("policy B masked another instance's remembered Bot credential")
	}
	global := Masker()
	if global == nil || global.String(valueA.Value) == valueA.Value || global.String(valueB.Value) == valueB.Value {
		t.Fatal("legacy process-wide masker lost a remembered Bot credential")
	}
	if got := RedactErrorFor(policyA, errors.New("failed "+valueA.Value+" "+valueB.Value)); strings.Contains(got, valueA.Value) || !strings.Contains(got, valueB.Value) {
		t.Fatalf("RedactErrorFor(policyA) = %q", got)
	}
}

func TestInstancePolicyHostSecretPathsAreScoped(t *testing.T) {
	home := t.TempDir()
	bot := filepath.Join(home, "instance-a", "bot-channels")
	team := filepath.Join(home, "instance-b", "team")
	for _, p := range []string{bot, team} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a := NewPolicy(false, false, nil)
	a.AddHostSecretPaths(bot)
	b := NewPolicy(false, false, nil)
	b.AddHostSecretPaths(team)
	if !a.HostSecretPath(filepath.Join(bot, "connections.json")) {
		t.Fatal("policy A did not protect its own host secret path")
	}
	if b.HostSecretPath(filepath.Join(bot, "connections.json")) {
		t.Fatal("policy B inherited policy A's host secret path")
	}
	if !b.HostSecretTree(team) {
		t.Fatal("policy B did not protect its own host secret tree")
	}
	global := filepath.Join(home, "process-global")
	if err := os.MkdirAll(global, 0o700); err != nil {
		t.Fatal(err)
	}
	RegisterHostSecretPath(global)
	if a.HostSecretPath(filepath.Join(global, "slot")) {
		t.Fatal("instance policy inherited the process-wide host secret registry")
	}
	if !HostSecretPath(filepath.Join(global, "slot")) {
		t.Fatal("legacy nil-policy path lost the process-wide host secret registry")
	}
}
