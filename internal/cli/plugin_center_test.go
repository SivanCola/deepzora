package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func cliBuildBundle(t *testing.T, name, version string) []byte {
	t.Helper()
	manifest, _ := json.Marshal(map[string]any{
		"apiVersion": "deepzora.com/plugin/v2",
		"name":       name,
		"version":    version,
	})
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := manifest
	if err := tw.WriteHeader(&tar.Header{Name: pluginpkg.NativeManifest, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func cliDescriptor(t *testing.T, priv minisign.PrivateKey, id, name, version string, deps []plugincenter.Dependency) (plugincenter.Descriptor, []byte) {
	t.Helper()
	bundle := cliBuildBundle(t, name, version)
	sum := sha256.Sum256(bundle)
	desc := plugincenter.Descriptor{
		SchemaVersion: 1, ID: id, Name: name, Version: version, Platform: "any", Arch: "any",
		HostProtocol: plugincenter.DefaultHostProtocol, Digest: "sha256:" + hex.EncodeToString(sum[:]),
		BundleURL: "bundle-" + name + "-" + version + ".tar.gz", Dependencies: deps,
	}
	if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
		t.Fatal(err)
	}
	return desc, bundle
}

func TestPluginOfficialCLIRejectsInvalidSignatureAndMissingKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	pubA, privA, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB, _, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubAText, _ := pubA.MarshalText()
	pubBText, _ := pubB.MarshalText()
	desc, bundle := cliDescriptor(t, privA, "official/secure", "secure", "1.0.0", nil)
	descPath := filepath.Join(t.TempDir(), "secure.json")
	bundlePath := filepath.Join(t.TempDir(), "secure.tar.gz")
	raw, _ := json.Marshal(desc)
	if err := os.WriteFile(descPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundlePath, bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(descPath), desc.BundleURL), bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	assertNotInstalled := func() {
		t.Helper()
		if _, err := os.Stat(pluginpkg.InstallRoot(home, "secure")); !os.IsNotExist(err) {
			t.Fatalf("failed CLI verification created install dir: %v", err)
		}
		if installed, err := pluginpkg.LoadInstalled(home); err != nil || len(installed) != 0 {
			t.Fatalf("failed CLI verification loaded plugins: %+v, %v", installed, err)
		}
	}

	t.Run("untrusted public key", func(t *testing.T) {
		t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", string(pubBText))
		_ = captureStdout(t, func() {
			if rc := pluginCommand([]string{"official", filepath.Dir(descPath), desc.ID}); rc == 0 {
				t.Fatal("official preview succeeded with an untrusted public key")
			}
		})
		assertNotInstalled()
	})

	t.Run("missing public key", func(t *testing.T) {
		t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", "")
		_ = captureStdout(t, func() {
			if rc := pluginCommand([]string{"import", descPath, bundlePath}); rc == 0 {
				t.Fatal("offline import succeeded without a trusted public key")
			}
		})
		assertNotInstalled()
	})

	t.Run("tampered descriptor", func(t *testing.T) {
		t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", string(pubAText))
		tamperedDir := t.TempDir()
		tampered := desc
		tampered.Version = "9.9.9"
		tamperedRaw, _ := json.Marshal(tampered)
		if err := os.WriteFile(filepath.Join(tamperedDir, "secure.json"), tamperedRaw, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tamperedDir, desc.BundleURL), bundle, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = captureStdout(t, func() {
			if rc := pluginCommand([]string{"official", tamperedDir, desc.ID}); rc == 0 {
				t.Fatal("official preview succeeded with a tampered descriptor")
			}
		})
		assertNotInstalled()
	})

	t.Run("bundle digest mismatch", func(t *testing.T) {
		t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", string(pubAText))
		badBundle := filepath.Join(t.TempDir(), "secure.tar.gz")
		if err := os.WriteFile(badBundle, append(append([]byte(nil), bundle...), 'x'), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = captureStdout(t, func() {
			if rc := pluginCommand([]string{"import", descPath, badBundle}); rc == 0 {
				t.Fatal("offline import succeeded with a mismatched bundle digest")
			}
		})
		assertNotInstalled()
	})
}

func TestPluginOfficialCLIPlanInstallDisableRemove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubText, err := pub.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", string(pubText))
	dir := t.TempDir()
	depDesc, depBundle := cliDescriptor(t, priv, "official/dep", "dep", "1.0.0", nil)
	rootDesc, rootBundle := cliDescriptor(t, priv, "official/root", "root", "1.0.0", []plugincenter.Dependency{{ID: depDesc.ID, Version: ">=1.0.0"}})
	for _, pair := range []struct {
		desc   plugincenter.Descriptor
		bundle []byte
	}{{depDesc, depBundle}, {rootDesc, rootBundle}} {
		raw, _ := json.Marshal(pair.desc)
		if err := os.WriteFile(filepath.Join(dir, pair.desc.Name+".json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pair.desc.BundleURL), pair.bundle, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Preview prints a plan ID and writes nothing.
	preview := captureStdout(t, func() {
		if rc := pluginCommand([]string{"official", dir, rootDesc.ID, "--engine-version", "1.5.0"}); rc != 0 {
			t.Fatalf("official preview rc = %d", rc)
		}
	})
	var plan plugincenter.Plan
	if err := json.Unmarshal([]byte(preview), &plan); err != nil {
		t.Fatalf("preview JSON: %v\n%s", err, preview)
	}
	if plan.PlanID == "" || len(plan.Actions) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := os.Stat(pluginpkg.InstallRoot(home, "root")); !os.IsNotExist(err) {
		t.Fatal("preview wrote plugin files")
	}
	// Apply requires the exact plan ID.
	if rc := pluginCommand([]string{"official", dir, rootDesc.ID, "--yes", "--engine-version", "1.5.0"}); rc == 0 {
		t.Fatal("apply without plan-id succeeded")
	}
	apply := captureStdout(t, func() {
		if rc := pluginCommand([]string{"official", dir, rootDesc.ID, "--yes", "--plan-id", plan.PlanID, "--engine-version", "1.5.0"}); rc != 0 {
			t.Fatalf("official apply rc = %d", rc)
		}
	})
	if !strings.Contains(apply, plan.PlanID) {
		t.Fatalf("apply output missing plan id: %s", apply)
	}
	if _, _, err := pluginpkg.ParseDir(pluginpkg.InstallRoot(home, "root")); err != nil {
		t.Fatalf("installed root: %v", err)
	}
	// Disable/enable route through the center for official artifacts.
	if rc := pluginCommand([]string{"disable", "root"}); rc != 0 {
		t.Fatalf("disable rc = %d", rc)
	}
	if installed, _ := pluginpkg.LoadInstalled(home); len(installed) != 1 || installed[0].Installed.Name != "dep" {
		t.Fatalf("disabled official plugin still loaded: %+v", installed)
	}
	if rc := pluginCommand([]string{"enable", "root"}); rc != 0 {
		t.Fatalf("enable rc = %d", rc)
	}
	// Removing a dependency with a dependent refuses unless --cascade is passed.
	if rc := pluginCommand([]string{"remove", "dep", "--yes"}); rc == 0 {
		t.Fatal("dependent uninstall succeeded without --cascade")
	}
	if rc := pluginCommand([]string{"remove", "dep", "--yes", "--cascade"}); rc != 0 {
		t.Fatalf("cascade uninstall rc = %d", rc)
	}
	for _, name := range []string{"dep", "root"} {
		if _, err := os.Stat(pluginpkg.InstallRoot(home, name)); !os.IsNotExist(err) {
			t.Fatalf("removed plugin dir still exists: %s", name)
		}
	}
	if entries, err := plugincenter.New(plugincenter.Options{Home: home, Keys: []minisign.PublicKey{pub}}); err == nil {
		if lock, err := entries.Installed(); err != nil || len(lock) != 0 {
			t.Fatalf("center lock not cleared: %+v, %v", lock, err)
		}
	}
}
