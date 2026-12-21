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

func officialTestArtifact(t *testing.T, priv minisign.PrivateKey, id, name, version string) (plugincenter.Descriptor, []byte) {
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
	repo := plugincenter.StaticRepository{Bundles: map[string][]byte{}}
	desc, bundle := officialTestArtifact(t, priv, "official/scheduler", "scheduler", "0.1.0")
	repo.Descriptors = append(repo.Descriptors, desc)
	repo.Bundles[desc.Digest] = bundle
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
	got := OfficialModuleIDsForUsage(Usage{HeartbeatTasks: true, Plugins: true, PendingApprovals: true})
	if len(got) != 1 || got[0] != "official/scheduler" {
		t.Fatalf("OfficialModuleIDsForUsage = %v, want official/scheduler", got)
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
		Usage:      Usage{HeartbeatTasks: true},
	}
	entries, err := InstallUsedOfficialModules(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Descriptor.ID != "official/scheduler" || !entries[0].Enabled {
		t.Fatalf("installed entries = %+v, want enabled scheduler", entries)
	}
	center, err := plugincenter.New(plugincenter.Options{
		Home: home,
		Keys: []minisign.PublicKey{pub},
		Host: officialTestHost(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(ctx, "official/scheduler", false); err != nil {
		t.Fatal(err)
	}
	again, err := InstallUsedOfficialModules(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 1 || again[0].Descriptor.ID != "official/scheduler" || again[0].Enabled {
		t.Fatalf("repeated automatic install re-enabled a disabled module: %+v", again)
	}
}

func TestInstallUsedOfficialModulesResumesAfterPartialFailure(t *testing.T) {
	pub, repo := officialTestRepository(t)
	if len(repo.Descriptors) != 1 {
		t.Fatalf("fixture descriptors = %+v", repo.Descriptors)
	}
	bundle := repo.Bundles[repo.Descriptors[0].Digest]
	delete(repo.Bundles, repo.Descriptors[0].Digest)
	home := t.TempDir()
	opts := OfficialModuleInstallOptions{
		Home:       home,
		Repository: repo,
		PublicKeys: []minisign.PublicKey{pub},
		Host:       officialTestHost(),
		Usage:      Usage{HeartbeatTasks: true},
	}
	if _, err := InstallUsedOfficialModules(context.Background(), opts); err == nil {
		t.Fatal("missing scheduler bundle unexpectedly succeeded")
	}
	center, err := plugincenter.New(plugincenter.Options{Home: home, Keys: []minisign.PublicKey{pub}, Host: officialTestHost()})
	if err != nil {
		t.Fatal(err)
	}
	partial, err := center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(partial) != 0 {
		t.Fatalf("partial install state = %+v, want empty", partial)
	}
	repo.Bundles[repo.Descriptors[0].Digest] = bundle
	entries, err := InstallUsedOfficialModules(context.Background(), opts)
	if err != nil {
		t.Fatalf("retry after restoring artifact: %v", err)
	}
	if len(entries) != 1 || entries[0].Descriptor.ID != "official/scheduler" || !entries[0].Enabled || entries[0].Descriptor.Version != "0.1.0" {
		t.Fatalf("retried entries = %+v", entries)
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
		Usage:      Usage{HeartbeatTasks: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("installed entries = %+v, want 1", entries)
	}
	disabled := false
	cfg := config.Default()
	cfg.Modules.Scheduler = &disabled
	selection := modules.ResolveAt(home, home, cfg)
	scheduler := selection.State(modules.Scheduler)
	if !scheduler.Installed || scheduler.Enabled || scheduler.Source != "plugincenter:official/scheduler" {
		t.Fatalf("scheduler legacy narrowing = %+v", scheduler)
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
	if err == nil {
		t.Fatal("missing scheduler artifact unexpectedly succeeded")
	}
}
