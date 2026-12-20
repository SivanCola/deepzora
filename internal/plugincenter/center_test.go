package plugincenter

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

type testArtifact struct {
	desc   Descriptor
	bundle []byte
}

func newTestKeys(t *testing.T) (minisign.PublicKey, minisign.PrivateKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func makeManifest(t *testing.T, name, version string) []byte {
	t.Helper()
	manifest := map[string]any{
		"apiVersion":  "deepzora.com/plugin/v2",
		"name":        name,
		"version":     version,
		"description": "test artifact " + name,
		"contributes": map[string]any{"skills": []string{"skills"}},
		"runtime": map[string]any{
			"command":      "${DEEPZORA_PLUGIN_ROOT}/bin/runner",
			"args":         []string{"--serve"},
			"required":     true,
			"intercepts":   []string{"tool.before"},
			"capabilities": []string{"interceptors"},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func makeBundle(t *testing.T, name, version string, extra map[string]string) []byte {
	t.Helper()
	files := map[string]string{
		pluginpkg.NativeManifest: string(makeManifest(t, name, version)),
		"skills/demo/SKILL.md":   "---\nname: demo\ndescription: demo skill\n---\nUse the demo skill.\n",
		"bin/runner":             "#!/bin/sh\necho runner\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	// deterministic order not required for digest tests, but keep stable
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	for _, name := range names {
		mode := int64(0o644)
		if strings.HasPrefix(name, "bin/") {
			mode = 0o755
		}
		body := []byte(files[name])
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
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

func makeArtifact(t *testing.T, priv minisign.PrivateKey, id, name, version string, opts ...func(*Descriptor)) testArtifact {
	t.Helper()
	bundle := makeBundle(t, name, version, nil)
	desc := Descriptor{
		SchemaVersion: 1,
		ID:            id,
		Name:          name,
		Version:       version,
		Description:   "test artifact " + name,
		Platform:      "darwin",
		Arch:          "arm64",
		HostProtocol:  DefaultHostProtocol,
		Digest:        digestBytes(bundle),
		BundleURL:     "bundle-" + strings.ReplaceAll(id, "/", "_") + "-" + version + ".tar.gz",
	}
	for _, opt := range opts {
		opt(&desc)
	}
	if err := SignDescriptor(priv, &desc); err != nil {
		t.Fatalf("SignDescriptor(%s): %v", id, err)
	}
	return testArtifact{desc: desc, bundle: bundle}
}

func newTestCenter(t *testing.T, pub minisign.PublicKey) *Center {
	t.Helper()
	center, err := New(Options{
		Home: t.TempDir(),
		Keys: []minisign.PublicKey{pub},
		Host: HostEnvironment{Platform: "darwin", Arch: "arm64", EngineVersion: "1.5.0", HostProtocol: DefaultHostProtocol},
	})
	if err != nil {
		t.Fatal(err)
	}
	return center
}

func staticRepo(artifacts ...testArtifact) StaticRepository {
	repo := StaticRepository{Bundles: map[string][]byte{}}
	for _, a := range artifacts {
		repo.Descriptors = append(repo.Descriptors, a.desc)
		repo.Bundles[a.desc.Digest] = a.bundle
	}
	return repo
}

func installArtifact(t *testing.T, center *Center, repo Repository, req InstallRequest) (Plan, InstallResult) {
	t.Helper()
	req.PlanID = ""
	plan, err := center.Plan(context.Background(), repo, req)
	if err != nil {
		t.Fatalf("Plan(%s): %v", req.ID, err)
	}
	req.PlanID = plan.PlanID
	result, err := center.Apply(context.Background(), repo, req)
	if err != nil {
		t.Fatalf("Apply(%s): %v", req.ID, err)
	}
	return plan, result
}

func TestDescriptorSignatureDigestAndTamper(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	art := makeArtifact(t, priv, "official/alpha", "alpha", "1.0.0")
	if err := VerifyDescriptor(art.desc, center.keys); err != nil {
		t.Fatalf("valid descriptor rejected: %v", err)
	}
	if err := VerifyDescriptor(art.desc, nil); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("missing keys error = %v", err)
	}
	tampered := art.desc
	tampered.Description = "tampered"
	if err := VerifyDescriptor(tampered, center.keys); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("tampered descriptor error = %v, want invalid signature", err)
	}
	otherPub, _ := newTestKeys(t)
	if err := VerifyDescriptor(art.desc, []minisign.PublicKey{otherPub}); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong key error = %v", err)
	}

	// Digest mismatch fails planning.
	bad := art
	bad.desc.Digest = digestBytes([]byte("other bytes"))
	if err := SignDescriptor(priv, &bad.desc); err != nil {
		t.Fatal(err)
	}
	repo := staticRepo(bad)
	repo.Bundles[bad.desc.Digest] = art.bundle
	if _, err := center.Plan(context.Background(), repo, InstallRequest{ID: bad.desc.ID}); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("digest mismatch error = %v", err)
	}

	// Path traversal bundle fails closed.
	evil := maliciousBundle(t)
	desc := art.desc
	desc.ID = "official/evil"
	desc.Name = "evil"
	desc.Digest = digestBytes(evil)
	if err := SignDescriptor(priv, &desc); err != nil {
		t.Fatal(err)
	}
	evilRepo := StaticRepository{Descriptors: []Descriptor{desc}, Bundles: map[string][]byte{desc.Digest: evil}}
	if _, err := center.Plan(context.Background(), evilRepo, InstallRequest{ID: desc.ID}); err == nil {
		t.Fatal("path traversal bundle was accepted")
	}
}

func maliciousBundle(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("escape")
	if err := tw.WriteHeader(&tar.Header{Name: "../escape.txt", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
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

func TestPlatformEngineProtocolCompatibility(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	base := makeArtifact(t, priv, "official/alpha", "alpha", "1.0.0")
	cases := []struct {
		name string
		opts func(*Descriptor)
	}{
		{"platform", func(d *Descriptor) { d.Platform = "windows" }},
		{"arch", func(d *Descriptor) { d.Arch = "amd64" }},
		{"host-protocol", func(d *Descriptor) { d.HostProtocol = "deepzora.host/v2" }},
		{"engine-range", func(d *Descriptor) { d.EngineVersion = ">=2.0.0" }},
		{"unknown-engine", func(d *Descriptor) { d.EngineVersion = ">=1.0.0" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			art := makeArtifact(t, priv, "official/"+tc.name, "plugin"+strings.ReplaceAll(tc.name, "-", ""), "1.0.0", tc.opts)
			hostCenter := center
			if tc.name == "unknown-engine" {
				host, err := New(Options{Home: t.TempDir(), Keys: []minisign.PublicKey{pub}, Host: HostEnvironment{Platform: "darwin", Arch: "arm64", HostProtocol: DefaultHostProtocol}})
				if err != nil {
					t.Fatal(err)
				}
				hostCenter = host
			}
			if _, err := hostCenter.Plan(context.Background(), staticRepo(art), InstallRequest{ID: art.desc.ID}); !errors.Is(err, ErrIncompatible) {
				t.Fatalf("incompatible artifact error = %v, want ErrIncompatible: %v", err, base.desc)
			}
		})
	}
}

func TestDependencyResolutionConflictAndCycle(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)

	// Version conflict between siblings.
	root := makeArtifact(t, priv, "official/root", "root", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/a", Version: ">=1.0.0"}, {ID: "official/c", Version: ">=1.0.0"}}
	})
	a := makeArtifact(t, priv, "official/a", "a", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/b", Version: ">=2.0.0"}}
	})
	c := makeArtifact(t, priv, "official/c", "c", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/b", Version: "<2.0.0"}}
	})
	b1 := makeArtifact(t, priv, "official/b", "b", "1.5.0")
	b2 := makeArtifact(t, priv, "official/b", "b", "2.5.0")
	repo := staticRepo(root, a, c, b1, b2)
	if _, err := center.Plan(context.Background(), repo, InstallRequest{ID: root.desc.ID}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("version conflict error = %v", err)
	}
	if _, err := center.Plan(context.Background(), repo, InstallRequest{ID: root.desc.ID, Version: ">=9.0.0"}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("root range conflict error = %v", err)
	}
	// Missing dependency.
	missing := makeArtifact(t, priv, "official/missing", "missing", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/nope", Version: ">=1.0.0"}}
	})
	if _, err := center.Plan(context.Background(), staticRepo(missing), InstallRequest{ID: missing.desc.ID}); !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("missing dependency error = %v", err)
	}
	// Cycle.
	ca := makeArtifact(t, priv, "official/cycle-a", "cyclea", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/cycle-b", Version: ">=1.0.0"}}
	})
	cb := makeArtifact(t, priv, "official/cycle-b", "cycleb", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/cycle-a", Version: ">=1.0.0"}}
	})
	if _, err := center.Plan(context.Background(), staticRepo(ca, cb), InstallRequest{ID: ca.desc.ID}); !errors.Is(err, ErrDependencyCycle) {
		t.Fatalf("dependency cycle error = %v", err)
	}
}

func TestInstallPlanLockDependenciesAndPreview(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	dep := makeArtifact(t, priv, "official/dep", "dep", "1.2.0")
	root := makeArtifact(t, priv, "official/root", "root", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/dep", Version: ">=1.0.0"}}
	})
	repo := staticRepo(root, dep)
	plan, err := center.Plan(context.Background(), repo, InstallRequest{ID: root.desc.ID})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.PlanID == "" || len(plan.Actions) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Actions[0].ID != dep.desc.ID || plan.Actions[0].Operation != "install" || plan.Actions[1].ID != root.desc.ID {
		t.Fatalf("dependency order/actions = %+v", plan.Actions)
	}
	if len(plan.Actions[0].Execution) == 0 || !strings.Contains(strings.Join(plan.Actions[0].Execution, "\n"), "runtime:") {
		t.Fatalf("execution preview = %v", plan.Actions[0].Execution)
	}
	// Plan must not write anything.
	if _, err := os.Stat(pluginpkg.InstallRoot(center.home, "root")); !os.IsNotExist(err) {
		t.Fatal("Plan wrote plugin files")
	}
	if _, err := os.Stat(centerStatePath(center.home)); !os.IsNotExist(err) {
		t.Fatal("Plan wrote center state")
	}
	// Plan ID mismatch fails closed without writing.
	badReq := InstallRequest{ID: root.desc.ID, PlanID: "deadbeef"}
	if _, err := center.Apply(context.Background(), repo, badReq); !errors.Is(err, ErrPlanMismatch) {
		t.Fatalf("plan mismatch error = %v", err)
	}
	if _, err := os.Stat(pluginpkg.InstallRoot(center.home, "root")); !os.IsNotExist(err) {
		t.Fatal("mismatched Apply wrote files")
	}
	badReq.PlanID = plan.PlanID
	result, err := center.Apply(context.Background(), repo, badReq)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.PlanID != plan.PlanID || len(result.Installed) != 2 {
		t.Fatalf("result = %+v", result)
	}
	// Both package trees and state records exist and are disabled/enabled as planned.
	for _, name := range []string{"dep", "root"} {
		dir := pluginpkg.InstallRoot(center.home, name)
		pkg, _, err := pluginpkg.ParseDir(dir)
		if err != nil || pkg.Manifest.Name != name {
			t.Fatalf("installed %s manifest = %+v, %v", name, pkg.Manifest, err)
		}
	}
	st, err := pluginpkg.LoadState(center.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Plugins) != 2 {
		t.Fatalf("plugin state = %+v", st.Plugins)
	}
	for _, p := range st.Plugins {
		if !p.Enabled || !strings.HasPrefix(p.Source, "plugincenter:official/") {
			t.Fatalf("installed entry = %+v", p)
		}
	}
	entries, err := center.Installed()
	if err != nil || len(entries) != 2 || entries[0].Descriptor.ID != "official/dep" {
		t.Fatalf("locked entries = %+v, %v", entries, err)
	}

	// A later install prefers the locked dependency version over a newer repo version.
	depNew := makeArtifact(t, priv, "official/dep", "dep", "1.5.0")
	root2 := makeArtifact(t, priv, "official/root2", "root2", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/dep", Version: ">=1.0.0"}}
	})
	repo2 := staticRepo(root2, dep, depNew)
	plan2, err := center.Plan(context.Background(), repo2, InstallRequest{ID: root2.desc.ID})
	if err != nil {
		t.Fatalf("Plan root2: %v", err)
	}
	for _, action := range plan2.Actions {
		if action.ID == "official/dep" {
			if action.Version != "1.2.0" || action.Operation != "keep" {
				t.Fatalf("locked dependency not kept: %+v", action)
			}
		}
	}
	// Reinstalling/updating an existing root requires Replace and rejects same plan.
	if _, err := center.Plan(context.Background(), repo, InstallRequest{ID: root.desc.ID}); !errors.Is(err, ErrAlreadyInstalled) {
		t.Fatalf("existing install without replace error = %v", err)
	}
}

func TestOfflineImportAndHTTPRepositoryWithoutGit(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	art := makeArtifact(t, priv, "official/offline", "offline", "1.0.0")
	dir := t.TempDir()
	descName := "offline.artifact.json"
	if err := os.WriteFile(filepath.Join(dir, descName), mustJSON(t, art.desc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, art.desc.BundleURL), art.bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	offline, err := OpenOfflineRepository(dir)
	if err != nil {
		t.Fatalf("OpenOfflineRepository: %v", err)
	}
	plan, err := center.Plan(context.Background(), offline, InstallRequest{ID: art.desc.ID})
	if err != nil {
		t.Fatalf("offline Plan: %v", err)
	}
	if _, err := center.Apply(context.Background(), offline, InstallRequest{ID: art.desc.ID, PlanID: plan.PlanID}); err != nil {
		t.Fatalf("offline Apply: %v", err)
	}
	if _, err := os.Stat(pluginpkg.InstallRoot(center.home, "offline")); err != nil {
		t.Fatal(err)
	}

	// HTTP repository test (loopback HTTP allowed) with no Git invocation.
	httpArt := makeArtifact(t, priv, "official/http", "httpart", "1.0.0")
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			doc := map[string]any{"schemaVersion": 1, "artifacts": []Descriptor{httpArt.desc}}
			_ = json.NewEncoder(w).Encode(doc)
		case "/" + strings.TrimPrefix(httpArt.desc.BundleURL, "/"):
			_, _ = w.Write(httpArt.bundle)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	httpDesc := httpArt.desc
	httpDesc.BundleURL = server.URL + "/" + httpArt.desc.BundleURL
	if err := SignDescriptor(priv, &httpDesc); err != nil {
		t.Fatal(err)
	}
	httpRepo := &HTTPRepository{IndexURL: server.URL + "/index.json"}
	httpPlan, err := center.Plan(context.Background(), httpRepo, InstallRequest{ID: httpDesc.ID})
	if err != nil {
		t.Fatalf("HTTP Plan: %v", err)
	}
	if _, err := center.Apply(context.Background(), httpRepo, InstallRequest{ID: httpDesc.ID, PlanID: httpPlan.PlanID}); err != nil {
		t.Fatalf("HTTP Apply: %v", err)
	}
	if _, err := os.Stat(pluginpkg.InstallRoot(center.home, "httpart")); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPRepositoryInterruptedBundleDownloadPreservesInstalledVersion(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	v1 := makeArtifact(t, priv, "official/mod", "mod", "1.0.0")
	installArtifact(t, center, staticRepo(v1), InstallRequest{ID: v1.desc.ID, Replace: true})
	root := pluginpkg.InstallRoot(center.home, "mod")
	manifestBefore, err := os.ReadFile(filepath.Join(root, pluginpkg.NativeManifest))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifestBefore), `"version":"1.0.0"`) {
		t.Fatalf("v1 manifest = %s", manifestBefore)
	}

	v2 := makeArtifact(t, priv, "official/mod", "mod", "2.0.0")
	var interrupt atomic.Bool
	var bundleFetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"schemaVersion": 1, "artifacts": []Descriptor{v2.desc}})
		case "/" + v2.desc.BundleURL:
			bundleFetches.Add(1)
			if interrupt.Load() {
				w.Header().Set("Content-Length", strconv.Itoa(len(v2.bundle)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(v2.bundle[:len(v2.bundle)/2])
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				if hijacker, ok := w.(http.Hijacker); ok {
					if conn, _, err := hijacker.Hijack(); err == nil {
						_ = conn.Close()
					}
				}
				return
			}
			_, _ = w.Write(v2.bundle)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	repo := &HTTPRepository{IndexURL: server.URL + "/index.json"}
	plan, err := center.Plan(context.Background(), repo, InstallRequest{ID: v2.desc.ID, Replace: true})
	if err != nil {
		t.Fatalf("plan v2 update: %v", err)
	}

	// The preview succeeded; now the bundle connection is cut mid-transfer
	// when Apply re-fetches it. The installed v1 tree, lock and plugin state
	// must remain intact with no half-created transaction directory.
	interrupt.Store(true)
	if _, err := center.Apply(context.Background(), repo, InstallRequest{ID: v2.desc.ID, PlanID: plan.PlanID, Replace: true}); err == nil {
		t.Fatal("interrupted bundle download was accepted")
	}
	if bundleFetches.Load() < 2 {
		t.Fatalf("bundle fetches = %d, want preview + interrupted apply", bundleFetches.Load())
	}
	if _, err := os.Stat(transactionDir(center.home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transaction directory remained after failed download: %v", err)
	}
	entries, err := center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Descriptor.Version != "1.0.0" {
		t.Fatalf("installed lock after failed download = %+v", entries)
	}
	manifestAfter, err := os.ReadFile(filepath.Join(root, pluginpkg.NativeManifest))
	if err != nil {
		t.Fatal(err)
	}
	if string(manifestAfter) != string(manifestBefore) {
		t.Fatal("installed files changed after interrupted download")
	}
	stateAfter, err := pluginpkg.LoadState(center.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(stateAfter.Plugins) != 1 || stateAfter.Plugins[0].Version != "1.0.0" {
		t.Fatalf("plugin state after failed download = %+v", stateAfter.Plugins)
	}

	// Retrying the same plan once the connection is healthy completes the update.
	interrupt.Store(false)
	if _, err := center.Apply(context.Background(), repo, InstallRequest{ID: v2.desc.ID, PlanID: plan.PlanID, Replace: true}); err != nil {
		t.Fatalf("retry interrupted update: %v", err)
	}
	entries, err = center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Descriptor.Version != "2.0.0" {
		t.Fatalf("installed lock after retry = %+v", entries)
	}
	manifestUpgraded, err := os.ReadFile(filepath.Join(root, pluginpkg.NativeManifest))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifestUpgraded), `"version":"2.0.0"`) {
		t.Fatalf("upgraded manifest = %s", manifestUpgraded)
	}
	stateUpgraded, err := pluginpkg.LoadState(center.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(stateUpgraded.Plugins) != 1 || stateUpgraded.Plugins[0].Version != "2.0.0" {
		t.Fatalf("plugin state after retry = %+v", stateUpgraded.Plugins)
	}
	if _, err := os.Stat(transactionDir(center.home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transaction directory remained after successful retry: %v", err)
	}
}

func TestNameConflictAndNoAuthorizationTakeover(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	first := makeArtifact(t, priv, "official/one", "shared", "1.0.0")
	installArtifact(t, center, staticRepo(first), InstallRequest{ID: first.desc.ID})

	// A different package trying to reuse the same name is rejected even with Replace.
	second := makeArtifact(t, priv, "official/two", "shared", "1.0.0")
	_, err := center.Plan(context.Background(), staticRepo(first, second), InstallRequest{ID: second.desc.ID, Replace: true})
	if !errors.Is(err, ErrNameConflict) {
		t.Fatalf("name conflict error = %v", err)
	}
	// A community-installed plugin also owns its name.
	if err := pluginpkg.SaveState(center.home, pluginpkg.State{Version: 1, Plugins: []pluginpkg.InstalledPlugin{{
		Name: "community", Source: "local:somewhere", Root: "plugins/community", Enabled: true,
	}}}); err != nil {
		t.Fatal(err)
	}
	third := makeArtifact(t, priv, "official/three", "community", "1.0.0")
	if _, err := center.Plan(context.Background(), staticRepo(third), InstallRequest{ID: third.desc.ID}); !errors.Is(err, ErrNameConflict) {
		t.Fatalf("community name takeover error = %v", err)
	}
}

func TestUpdatePreservesDisabledStateAndEnableDisable(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	v1 := makeArtifact(t, priv, "official/mod", "mod", "1.0.0")
	_, _ = installArtifact(t, center, staticRepo(v1), InstallRequest{ID: v1.desc.ID})
	if err := center.SetEnabled(context.Background(), v1.desc.ID, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if entries, _ := center.Installed(); len(entries) != 1 || entries[0].Enabled {
		t.Fatalf("disabled lock = %+v", entries)
	}
	v2 := makeArtifact(t, priv, "official/mod", "mod", "2.0.0")
	plan, err := center.Plan(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true})
	if err != nil {
		t.Fatalf("update plan: %v", err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Enabled {
		t.Fatalf("update did not preserve disabled state: %+v", plan.Actions)
	}
	if _, err := center.Apply(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true, PlanID: plan.PlanID}); err != nil {
		t.Fatalf("update apply: %v", err)
	}
	pkg, _, err := pluginpkg.ParseDir(pluginpkg.InstallRoot(center.home, "mod"))
	if err != nil || pkg.Manifest.Version != "2.0.0" {
		t.Fatalf("updated dir version = %+v, %v", pkg.Manifest, err)
	}
	st, _ := pluginpkg.LoadState(center.home)
	if len(st.Plugins) != 1 || st.Plugins[0].Enabled || st.Plugins[0].Version != "2.0.0" {
		t.Fatalf("plugin state after update = %+v", st.Plugins)
	}
	if err := center.SetEnabled(context.Background(), v2.desc.ID, true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st, _ = pluginpkg.LoadState(center.home)
	if !st.Plugins[0].Enabled {
		t.Fatal("enable did not persist")
	}
	// Corrupting the installed tree blocks enabling after disable.
	if err := center.SetEnabled(context.Background(), v2.desc.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginpkg.InstallRoot(center.home, "mod"), pluginpkg.NativeManifest), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(context.Background(), v2.desc.ID, true); err == nil {
		t.Fatal("enable accepted a corrupted installed tree")
	}
}

func TestInterruptedUpdateAndUninstallRecover(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	v1 := makeArtifact(t, priv, "official/mod", "mod", "1.0.0")
	_, _ = installArtifact(t, center, staticRepo(v1), InstallRequest{ID: v1.desc.ID})
	v2 := makeArtifact(t, priv, "official/mod", "mod", "2.0.0")
	plan, err := center.Plan(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	center.crashAt = func(step string) bool { return step == "moved:mod" }
	_, err = center.Apply(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true, PlanID: plan.PlanID})
	if !errors.Is(err, errSimulatedCrash) {
		t.Fatalf("simulated crash error = %v", err)
	}
	if !pathExists(transactionDir(center.home)) {
		t.Fatal("simulated crash did not leave a transaction journal")
	}
	// Before recovery the filesystem may show the new tree, but the lock/state
	// still points at v1; recovery must restore both consistently.
	center.crashAt = nil
	if err := center.Recover(context.Background()); err != nil {
		t.Fatalf("Recover after update crash: %v", err)
	}
	pkg, _, err := pluginpkg.ParseDir(pluginpkg.InstallRoot(center.home, "mod"))
	if err != nil || pkg.Manifest.Version != "1.0.0" {
		t.Fatalf("recovery did not restore v1 tree: %+v, %v", pkg.Manifest, err)
	}
	entries, _ := center.Installed()
	if len(entries) != 1 || entries[0].Descriptor.Version != "1.0.0" {
		t.Fatalf("recovery lock = %+v", entries)
	}
	if pathExists(transactionDir(center.home)) {
		t.Fatal("recovery left transaction dir")
	}

	// Interrupted uninstall also restores the previous tree and state.
	center.crashAt = func(step string) bool { return step == "uninstalled:mod" }
	_, err = center.Uninstall(context.Background(), UninstallRequest{ID: v1.desc.ID})
	if !errors.Is(err, errSimulatedCrash) {
		t.Fatalf("simulated uninstall crash error = %v", err)
	}
	center.crashAt = nil
	if err := center.Recover(context.Background()); err != nil {
		t.Fatalf("Recover after uninstall crash: %v", err)
	}
	if _, _, err := pluginpkg.ParseDir(pluginpkg.InstallRoot(center.home, "mod")); err != nil {
		t.Fatalf("uninstall recovery lost tree: %v", err)
	}
	if entries, _ := center.Installed(); len(entries) != 1 {
		t.Fatalf("uninstall recovery lock = %+v", entries)
	}
	// Stale transaction directory without journal is discarded.
	if err := os.MkdirAll(transactionDir(center.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := center.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pathExists(transactionDir(center.home)) {
		t.Fatal("stale transaction without journal survived recovery")
	}
}

func TestUninstallDependencyImpactAndConfigPreserved(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	dep := makeArtifact(t, priv, "official/dep", "dep", "1.0.0")
	root := makeArtifact(t, priv, "official/root", "root", "1.0.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: dep.desc.ID, Version: ">=1.0.0"}}
	})
	_, _ = installArtifact(t, center, staticRepo(dep, root), InstallRequest{ID: root.desc.ID})
	configPath := filepath.Join(center.home, "config.toml")
	if err := os.WriteFile(configPath, []byte("keep = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := center.PlanUninstall(context.Background(), UninstallRequest{ID: dep.desc.ID})
	if err != nil {
		t.Fatalf("PlanUninstall: %v", err)
	}
	if len(plan.Dependents) != 1 || plan.Dependents[0] != root.desc.ID || !plan.ConfigPreserved {
		t.Fatalf("impact = %+v", plan)
	}
	if _, err := center.Uninstall(context.Background(), UninstallRequest{ID: dep.desc.ID}); !errors.Is(err, ErrDependents) {
		t.Fatalf("uninstall dependent error = %v", err)
	}
	if _, err := os.Stat(pluginpkg.InstallRoot(center.home, "dep")); err != nil {
		t.Fatal("refused uninstall removed dependency files")
	}
	result, err := center.Uninstall(context.Background(), UninstallRequest{ID: dep.desc.ID, Cascade: true})
	if err != nil {
		t.Fatalf("cascade uninstall: %v", err)
	}
	if len(result.Removed) != 2 || !result.ConfigPreserved {
		t.Fatalf("uninstall result = %+v", result)
	}
	for _, name := range []string{"dep", "root"} {
		if pathExists(pluginpkg.InstallRoot(center.home, name)) {
			t.Fatalf("uninstall left %s tree", name)
		}
	}
	if entries, _ := center.Installed(); len(entries) != 0 {
		t.Fatalf("uninstall left lock entries: %+v", entries)
	}
	if got, err := os.ReadFile(configPath); err != nil || string(got) != "keep = true\n" {
		t.Fatalf("config not preserved: %q, %v", got, err)
	}
	if _, err := center.Uninstall(context.Background(), UninstallRequest{ID: "official/nope"}); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("unknown uninstall error = %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
