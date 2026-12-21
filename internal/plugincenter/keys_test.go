package plugincenter

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"aead.dev/minisign"
)

func TestTrustedPublicKeysMergesBuiltinEnvAndFiles(t *testing.T) {
	pubA, _, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB, _, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubC, _, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "release.pub")
	if err := os.WriteFile(keyFile, []byte(pubB.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	previousBuiltin := BuiltinPublicKey
	BuiltinPublicKey = pubC.String()
	t.Cleanup(func() { BuiltinPublicKey = previousBuiltin })
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", pubA.String())

	keys, err := TrustedPublicKeys(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 {
		t.Fatalf("trusted keys = %d, want 3", len(keys))
	}
	got := map[string]bool{}
	for _, key := range keys {
		got[key.String()] = true
	}
	for _, want := range []minisign.PublicKey{pubA, pubB, pubC} {
		if !got[want.String()] {
			t.Fatalf("missing trusted key %s", want.String())
		}
	}

	BuiltinPublicKey = ""
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", "")
	if _, err := TrustedPublicKeys(); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("empty key sources error = %v, want ErrUntrustedKey", err)
	}
}
