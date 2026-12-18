package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestOrganizerManifestParses(t *testing.T) {
	pkg, _, err := pluginpkg.ParseDir(".")
	if err != nil {
		t.Fatalf("ParseDir: %v", err)
	}
	if pkg.ManifestKind != "deepzora" || pkg.Manifest.Name != "docs-organizer" || pkg.Manifest.Runtime == nil {
		t.Fatalf("manifest = %+v runtime=%+v", pkg.Manifest, pkg.Manifest.Runtime)
	}
	if pkg.Manifest.Runtime.Command != "${DEEPZORA_PLUGIN_ROOT}/bin/docs-organizer" {
		t.Fatalf("runtime command = %q", pkg.Manifest.Runtime.Command)
	}
	var actions []string
	for _, c := range pkg.Manifest.Provides {
		if strings.EqualFold(c.Kind, "uiaction") {
			actions = append(actions, c.ID)
		}
	}
	if strings.Join(actions, ",") != "organize,apply,cancel" {
		t.Fatalf("provided ui actions = %v", actions)
	}
}

func TestOrganizerScanApplyAndCancelWriteOnce(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"docs/intro.md":       "# Intro\n",
		"api-reference.md":    "# API\n",
		"misc/random-file.md": "# Misc\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := &organizer{workspaceRoot: root, sessionID: "s1", generation: 3}
	items := o.scanDocuments("")
	if len(items) != 3 {
		t.Fatalf("scan items = %+v", items)
	}
	buckets := map[string]string{}
	for _, item := range items {
		buckets[item.ID] = item.Bucket
	}
	if buckets["docs/intro.md"] != "guides" || buckets["api-reference.md"] != "reference" || buckets["misc/random-file.md"] != "archive" {
		t.Fatalf("proposed buckets = %v", buckets)
	}
	assignments := parseAssignments(`[{"id":"docs/intro.md","bucket":"archive"},{"id":"api-reference.md","bucket":"guides"}]`)
	path, wrote, err := o.writeSummary(assignments)
	if err != nil || !wrote {
		t.Fatalf("first writeSummary = wrote:%v err:%v", wrote, err)
	}
	body, _ := os.ReadFile(path)
	if !strings.Contains(string(body), "## Archive\n- docs/intro.md") || !strings.Contains(string(body), "## Guides\n- api-reference.md") {
		t.Fatalf("summary = %q", body)
	}
	if _, wroteAgain, err := o.writeSummary(assignments); err != nil || wroteAgain {
		t.Fatalf("second writeSummary = wrote:%v err:%v", wroteAgain, err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(body) {
		t.Fatal("second apply changed the summary")
	}
}
