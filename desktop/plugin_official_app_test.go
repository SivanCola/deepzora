package service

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
	"runtime"
	"testing"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func makeOfficialTestBundle(t *testing.T, name, version string) []byte {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"apiVersion":  pluginpkg.ManifestAPIVersionV2,
		"name":        name,
		"version":     version,
		"description": "desktop official plugin test",
		"contributes": map[string]any{"skills": []string{"skills"}},
		"runtime": map[string]any{
			"command":      "${DEEPZORA_PLUGIN_ROOT}/bin/runner",
			"args":         []string{"--serve"},
			"required":     true,
			"intercepts":   []string{"tool.before"},
			"capabilities": []string{"interceptors"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		pluginpkg.NativeManifest: string(manifest),
		"skills/demo/SKILL.md":   "---\nname: demo\ndescription: demo skill\n---\nUse demo.\n",
		"bin/runner":             "#!/bin/sh\necho runner\n",
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for path, body := range files {
		mode := int64(0o644)
		if path == "bin/runner" {
			mode = 0o755
		}
		data := []byte(body)
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDesktopOfficialPluginDiscoverPlanInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	t.Setenv("DEEPZORA_STATE_HOME", home)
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
	bundle := makeOfficialTestBundle(t, "official-demo", "1.0.0")
	sum := sha256.Sum256(bundle)
	desc := plugincenter.Descriptor{
		SchemaVersion: 1, ID: "official/demo", Name: "official-demo", Version: "1.0.0",
		Description: "desktop official plugin test",
		Platform:    runtime.GOOS, Arch: runtime.GOARCH,
		HostProtocol: plugincenter.DefaultHostProtocol,
		Digest:       "sha256:" + hex.EncodeToString(sum[:]),
		BundleURL:    "official-demo-1.0.0.tar.gz",
	}
	if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
		t.Fatal(err)
	}
	rawDesc, err := json.Marshal(desc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "official-demo.artifact.json"), rawDesc, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, desc.BundleURL), bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	discoveredRaw, err := app.DiscoverOfficialPlugins(dir)
	if err != nil {
		t.Fatalf("DiscoverOfficialPlugins: %v", err)
	}
	var discovered []plugincenter.Descriptor
	if err := json.Unmarshal([]byte(discoveredRaw), &discovered); err != nil {
		t.Fatal(err)
	}
	if len(discovered) != 1 || discovered[0].ID != desc.ID || discovered[0].Dependencies != nil {
		t.Fatalf("discovered = %+v", discovered)
	}
	planRaw, err := app.PlanOfficialPlugin(dir, desc.ID, "", false, false)
	if err != nil {
		t.Fatalf("PlanOfficialPlugin: %v", err)
	}
	var plan plugincenter.Plan
	if err := json.Unmarshal([]byte(planRaw), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.PlanID == "" || plan.RootID != desc.ID || len(plan.Actions) != 1 || plan.Actions[0].Operation != "install" {
		t.Fatalf("plan = %+v", plan)
	}
	installedRoot := filepath.Join(home, "plugins", "official-demo")
	if _, err := os.Stat(installedRoot); err == nil {
		t.Fatal("PlanOfficialPlugin wrote the install tree")
	}
	installRaw, err := app.InstallOfficialPlugin(dir, desc.ID, plan.PlanID, "", false, false)
	if err != nil {
		t.Fatalf("InstallOfficialPlugin: %v", err)
	}
	var installed plugincenter.InstallResult
	if err := json.Unmarshal([]byte(installRaw), &installed); err != nil {
		t.Fatal(err)
	}
	if installed.PlanID != plan.PlanID || len(installed.Installed) != 1 {
		t.Fatalf("install = %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(installedRoot, pluginpkg.NativeManifest)); err != nil {
		t.Fatalf("installed manifest missing: %v", err)
	}
	state, err := pluginpkg.LoadState(home)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, plugin := range state.Plugins {
		if plugin.Name == "official-demo" && plugin.Source == "plugincenter:official/demo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pluginpkg state missing official demo: %+v", state.Plugins)
	}
	if _, err := app.InstallOfficialPlugin(dir, desc.ID, "wrong-plan-id", "", false, false); err == nil {
		t.Fatal("wrong plan id installed")
	}
}
