package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

func TestOrganizerNoPanelHostStillAppliesDefaultBuckets(t *testing.T) {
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
	in := bufio.NewReader(strings.NewReader(
		"{\"jsonrpc\":\"2.0\",\"id\":\"ext-1\",\"error\":{\"code\":-32000,\"message\":\"panel UI unavailable\"}}\n" +
			"{\"jsonrpc\":\"2.0\",\"id\":\"ext-2\",\"result\":{}}\n",
	))
	out := bufio.NewWriter(bytes.NewBuffer(nil))
	organized, rpcErr := o.action(in, out, json.RawMessage(`{"actionId":"organize","sessionId":"s1","generation":3,"args":{}}`))
	if rpcErr != nil {
		t.Fatalf("organize rpc error: %+v", rpcErr)
	}
	organizedMap, ok := organized.(map[string]any)
	if !ok || organizedMap["accepted"] != false || !strings.Contains(organizedMap["message"].(string), "panel publish failed") {
		t.Fatalf("organize without panel = %#v", organized)
	}
	if _, err := os.Stat(filepath.Join(root, "organize-summary.md")); !os.IsNotExist(err) {
		t.Fatal("failed panel publish still wrote summary")
	}
	applied, rpcErr := o.action(in, out, json.RawMessage(`{"actionId":"apply","sessionId":"s1","generation":3,"args":{}}`))
	if rpcErr != nil {
		t.Fatalf("apply rpc error: %+v", rpcErr)
	}
	appliedMap, ok := applied.(map[string]any)
	if !ok || appliedMap["accepted"] != true {
		t.Fatalf("apply without panel = %#v", applied)
	}
	body, err := os.ReadFile(filepath.Join(root, "organize-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "## Guides\n- docs/intro.md") ||
		!strings.Contains(string(body), "## Reference\n- api-reference.md") ||
		!strings.Contains(string(body), "## Archive\n- misc/random-file.md") {
		t.Fatalf("default summary = %q", body)
	}
}

func TestOrganizerConcurrentApplyWritesSummaryOnce(t *testing.T) {
	root := t.TempDir()
	o := &organizer{workspaceRoot: root}
	assignments := map[string]string{"docs/intro.md": "guides"}
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var wroteCount atomic.Int32
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, wrote, err := o.writeSummary(assignments)
			if err != nil {
				errs <- err
				return
			}
			if wrote {
				wroteCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent writeSummary: %v", err)
	}
	if wroteCount.Load() != 1 {
		t.Fatalf("concurrent apply wrote %d times, want exactly one", wroteCount.Load())
	}
	body, err := os.ReadFile(filepath.Join(root, "organize-summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "## Guides\n- docs/intro.md") {
		t.Fatalf("summary = %q", body)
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
