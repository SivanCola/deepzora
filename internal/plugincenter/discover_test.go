package plugincenter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCenterDiscoverListsVerifiedDescriptors(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	browser := makeArtifact(t, priv, "official/browser", "browser", "1.0.0")
	scheduler := makeArtifact(t, priv, "official/scheduler", "scheduler", "1.2.0", func(d *Descriptor) {
		d.Dependencies = []Dependency{{ID: "official/browser", Version: "^1.0.0"}}
	})
	repo := staticRepo(browser, scheduler)
	got, err := center.Discover(context.Background(), repo)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(got) != 2 || got[0].ID != "official/browser" || got[1].ID != "official/scheduler" {
		t.Fatalf("discovered = %+v", got)
	}
	if len(got[1].Dependencies) != 1 || got[1].Dependencies[0].ID != "official/browser" {
		t.Fatalf("dependency metadata missing: %+v", got[1].Dependencies)
	}
	if _, err := ListDescriptors(context.Background(), unsupportedRepo{}); err == nil {
		t.Fatal("unsupported repository listing succeeded")
	}
	untrusted, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrusted.Discover(context.Background(), repo); err != ErrUntrustedKey {
		t.Fatalf("untrusted discover error = %v, want ErrUntrustedKey", err)
	}
	tampered := staticRepo(browser)
	tampered.Descriptors[0].Version = "9.9.9"
	if _, err := center.Discover(context.Background(), tampered); err == nil {
		t.Fatal("tampered descriptor was accepted")
	}
}

func TestOpenRepositoryAndHTTPDiscovery(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	a := makeArtifact(t, priv, "official/browser", "browser", "1.0.0")
	dir := t.TempDir()
	raw, err := json.Marshal(a.desc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "browser.artifact.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, a.desc.BundleURL), a.bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := OpenRepository(dir)
	if err != nil {
		t.Fatalf("OpenRepository dir: %v", err)
	}
	got, err := center.Discover(context.Background(), repo)
	if err != nil || len(got) != 1 || got[0].ID != "official/browser" {
		t.Fatalf("offline discovery = %+v, %v", got, err)
	}
	index := map[string]any{"schemaVersion": 1, "artifacts": []Descriptor{a.desc}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.json" {
			_ = json.NewEncoder(w).Encode(index)
			return
		}
		_, _ = w.Write(a.bundle)
	}))
	t.Cleanup(server.Close)
	httpRepo, err := OpenRepository(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("OpenRepository http: %v", err)
	}
	got, err = center.Discover(context.Background(), httpRepo)
	if err != nil || len(got) != 1 || got[0].Digest != a.desc.Digest {
		t.Fatalf("http discovery = %+v, %v", got, err)
	}
}

type unsupportedRepo struct{}

func (unsupportedRepo) Versions(context.Context, string) ([]Descriptor, error) { return nil, nil }
func (unsupportedRepo) Fetch(context.Context, Descriptor) ([]byte, error)      { return nil, nil }
