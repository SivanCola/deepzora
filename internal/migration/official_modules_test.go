package migration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/plugincenter"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func officialTestBundle(t *testing.T, name, version string) []byte {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"apiVersion":  "deepzora.com/plugin/v2",
		"name":        name,
		"version":     version,
		"description": "official module fixture " + name,
	})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		pluginpkg.NativeManifest: string(manifest),
		"skills/guide/SKILL.md":  "---\nname: guide\ndescription: guide\n---\nGuide.\n",
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for path, body := range files {
		raw := []byte(body)
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: 0o644, Size: int64(len(raw)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(raw); err != nil {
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

func officialTestArtifact(t *testing.T, priv minisign.PrivateKey, id, name, version string, deps ...plugincenter.Dependency) (plugincenter.Descriptor, []byte) {
	t.Helper()
	bundle := officialTestBundle(t, name, version)
	sum := sha256.Sum256(bundle)
	desc := plugincenter.Descriptor{
		SchemaVersion: 1,
		ID:            id,
		Name:          name,
		Version:       version,
		Description:   "official module fixture " + name,
		Platform:      "darwin",
		Arch:          "arm64",
		HostProtocol:  plugincenter.DefaultHostProtocol,
		Digest:        "sha256:" + hex.EncodeToString(sum[:]),
		BundleURL:     "bundle-" + strings.ReplaceAll(id, "/", "_") + ".tar.gz",
		Dependencies:  deps,
	}
	if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
		t.Fatal(err)
	}
	return desc, bundle
}

func officialTestRepository(t *testing.T) (minisign.PublicKey, plugincenter.StaticRepository) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := []struct {
		id, name string
		deps     []plugincenter.Dependency
	}{
		{id: "official/browser", name: "browser"},
		{id: "official/team", name: "team"},
		{id: "official/scheduler", name: "scheduler"},
		{id: "official/bots", name: "bots", deps: []plugincenter.Dependency{{ID: "official/team", Version: "=0.1.0"}}},
	}
	repo := plugincenter.StaticRepository{Bundles: map[string][]byte{}}
	for _, item := range artifacts {
		desc, bundle := officialTestArtifact(t, priv, item.id, item.name, "0.1.0", item.deps...)
		repo.Descriptors = append(repo.Descriptors, desc)
		repo.Bundles[desc.Digest] = bundle
	}
	return pub, repo
}

func officialTestHost() plugincenter.HostEnvironment {
	return plugincenter.HostEnvironment{
		Platform:      "darwin",
		Arch:          "arm64",
		EngineVersion: "1.5.0",
		HostProtocol:  plugincenter.DefaultHostProtocol,
	}
}

func TestOfficialModuleIDsForUsageMapsUsedModulesInOrder(t *testing.T) {
	got := OfficialModuleIDsForUsage(Usage{BrowserProfile: true, TeamRoster: true, HeartbeatTasks: true, BotChannels: true})
	want := []string{"official/browser", "official/team", "official/scheduler", "official/bots"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("OfficialModuleIDsForUsage = %v, want %v", got, want)
	}
	if empty := OfficialModuleIDsForUsage(Usage{}); len(empty) != 0 {
		t.Fatalf("OfficialModuleIDsForUsage(empty) = %v, want none", empty)
	}
}

func TestInstallUsedOfficialModulesInstallsDependenciesAndPreservesDisabled(t *testing.T) {
	pub, repo := officialTestRepository(t)
	home := t.TempDir()
	ctx := context.Background()
	opts := OfficialModuleInstallOptions{
		Home:       home,
		Repository: repo,
		PublicKeys: []minisign.PublicKey{pub},
		Host:       officialTestHost(),
		Usage:      Usage{BrowserProfile: true, BotChannels: true},
	}
	entries, err := InstallUsedOfficialModules(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]plugincenter.LockEntry{}
	for _, entry := range entries {
		got[entry.Descriptor.ID] = entry
	}
	if len(got) != 3 {
		t.Fatalf("installed entries = %+v, want browser+bots+team", entries)
	}
	for _, id := range []string{"official/browser", "official/bots", "official/team"} {
		if entry, ok := got[id]; !ok || !entry.Enabled {
			t.Fatalf("installed entry %s = %+v, present=%v", id, entry, ok)
		}
	}
	if _, ok := got["official/scheduler"]; ok {
		t.Fatal("unused scheduler module was installed")
	}

	center, err := plugincenter.New(plugincenter.Options{
		Home: home,
		Keys: []minisign.PublicKey{pub},
		Host: officialTestHost(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(ctx, "official/browser", false); err != nil {
		t.Fatal(err)
	}
	again, err := InstallUsedOfficialModules(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range again {
		if entry.Descriptor.ID == "official/browser" && entry.Enabled {
			t.Fatal("repeated automatic install re-enabled a manually disabled module")
		}
	}
	if len(again) != 3 {
		t.Fatalf("repeated install changed artifact set: %+v", again)
	}
}

func TestInstallUsedOfficialModulesResumesAfterPartialFailure(t *testing.T) {
	pub, repo := officialTestRepository(t)
	var botsDigest string
	for _, desc := range repo.Descriptors {
		if desc.ID == "official/bots" {
			botsDigest = desc.Digest
		}
	}
	if botsDigest == "" {
		t.Fatal("fixture missing bots descriptor")
	}
	bundle := repo.Bundles[botsDigest]
	delete(repo.Bundles, botsDigest)
	home := t.TempDir()
	opts := OfficialModuleInstallOptions{
		Home:       home,
		Repository: repo,
		PublicKeys: []minisign.PublicKey{pub},
		Host:       officialTestHost(),
		Usage:      Usage{BrowserProfile: true, BotChannels: true},
	}
	if _, err := InstallUsedOfficialModules(context.Background(), opts); err == nil {
		t.Fatal("missing bots bundle unexpectedly succeeded")
	}
	center, err := plugincenter.New(plugincenter.Options{Home: home, Keys: []minisign.PublicKey{pub}, Host: officialTestHost()})
	if err != nil {
		t.Fatal(err)
	}
	partial, err := center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(partial) != 1 || partial[0].Descriptor.ID != "official/browser" {
		t.Fatalf("partial install state = %+v, want browser only", partial)
	}

	repo.Bundles[botsDigest] = bundle
	entries, err := InstallUsedOfficialModules(context.Background(), opts)
	if err != nil {
		t.Fatalf("retry after restoring artifact: %v", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.Descriptor.ID)
	}
	want := "official/bots,official/browser,official/team"
	if strings.Join(ids, ",") != want {
		t.Fatalf("retried install ids = %v, want %s", ids, want)
	}
	for _, entry := range entries {
		if entry.Descriptor.Version != "0.1.0" || !entry.Enabled {
			t.Fatalf("retried entry = %+v", entry)
		}
	}
}

func TestInstallUsedOfficialModulesRespectsLegacyConfigNarrowing(t *testing.T) {
	pub, repo := officialTestRepository(t)
	home := t.TempDir()
	entries, err := InstallUsedOfficialModules(context.Background(), OfficialModuleInstallOptions{
		Home:       home,
		Repository: repo,
		PublicKeys: []minisign.PublicKey{pub},
		Host:       officialTestHost(),
		Usage:      Usage{BrowserProfile: true, BotChannels: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("installed entries = %+v, want 3", entries)
	}
	disabled := false
	cfg := config.Default()
	cfg.Modules.Browser = &disabled
	cfg.Modules.Bots = &disabled
	selection := modules.ResolveAt(home, home, cfg)
	browser := selection.State(modules.Browser)
	if !browser.Installed || browser.Enabled || browser.Source != "plugincenter:official/browser" {
		t.Fatalf("browser legacy narrowing = %+v", browser)
	}
	bots := selection.State(modules.Bots)
	if !bots.Installed || bots.Enabled || bots.Source != "plugincenter:official/bots" {
		t.Fatalf("bots legacy narrowing = %+v", bots)
	}
	if team := selection.State(modules.Team); !team.Installed || !team.Enabled {
		t.Fatalf("team should stay enabled for its own use: %+v", team)
	}
}

func TestInstallUsedOfficialModulesReportsMissingArtifact(t *testing.T) {
	pub, repo := officialTestRepository(t)
	repo.Descriptors = repo.Descriptors[:0]
	home := t.TempDir()
	_, err := InstallUsedOfficialModules(context.Background(), OfficialModuleInstallOptions{
		Home:       home,
		Repository: repo,
		PublicKeys: []minisign.PublicKey{pub},
		Host:       officialTestHost(),
		Usage:      Usage{HeartbeatTasks: true},
	})
	if err == nil || !strings.Contains(err.Error(), "official/scheduler") {
		t.Fatalf("missing artifact error = %v", err)
	}
	if _, statErr := filepath.Abs(home); statErr != nil {
		t.Fatal(statErr)
	}
}
