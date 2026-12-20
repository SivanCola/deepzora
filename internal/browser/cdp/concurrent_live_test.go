//go:build !windows

package cdp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/browser"
)

// TestConcurrentExecutorsIsolateBrowsersAndExit audits WP-04's auxiliary-process
// boundary for the built-in browser: two CDP executors launch real headless
// Chrome processes concurrently, keep separate profile directories and page
// storage, and reap both process trees and owned profile directories on
// concurrent shutdown.
//
// Run with:
//
//	DEEPZORA_LIVE_CHROME=1 go test ./internal/browser/cdp \
//	  -run '^TestConcurrentExecutorsIsolateBrowsersAndExit$' -v -count=1 -timeout=2m
func TestConcurrentExecutorsIsolateBrowsersAndExit(t *testing.T) {
	if os.Getenv("DEEPZORA_LIVE_CHROME") != "1" {
		t.Skip("set DEEPZORA_LIVE_CHROME=1 to run the real Chrome concurrency audit")
	}
	if _, err := chromePath(""); err != nil {
		t.Skipf("Chrome binary unavailable: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/set" {
			_, _ = w.Write([]byte(`<!doctype html><div id="state"></div><script>localStorage.setItem("marker","A");document.getElementById("state").textContent="marker:"+localStorage.getItem("marker");</script>`))
			return
		}
		_, _ = w.Write([]byte(`<!doctype html><div id="state"></div><script>document.getElementById("state").textContent="marker:"+localStorage.getItem("marker");</script>`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	type launchResult struct {
		exec *Executor
		err  error
	}
	results := make([]launchResult, 2)
	var launchWG sync.WaitGroup
	for i := range results {
		launchWG.Add(1)
		go func(idx int) {
			defer launchWG.Done()
			exec, err := New(ctx, Options{
				Headless:        true,
				ArtifactDir:     filepath.Join(t.TempDir(), fmt.Sprintf("artifacts-%d", idx)),
				NavigateTimeout: 30 * time.Second,
			})
			results[idx] = launchResult{exec: exec, err: err}
		}(i)
	}
	launchWG.Wait()
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("executor %d launch: %v", i, res.err)
		}
		if res.exec == nil {
			t.Fatalf("executor %d launch returned nil", i)
		}
	}
	execs := []*Executor{results[0].exec, results[1].exec}
	t.Cleanup(func() {
		for _, exec := range execs {
			exec.Shutdown()
		}
	})

	pids := make([]int, len(execs))
	dirs := make([]string, len(execs))
	for i, exec := range execs {
		if exec.proc == nil || exec.proc.cmd == nil || exec.proc.cmd.Process == nil {
			t.Fatalf("executor %d did not own a launched browser process", i)
		}
		pids[i] = exec.proc.cmd.Process.Pid
		dirs[i] = exec.proc.dir
		if pids[i] <= 0 || dirs[i] == "" {
			t.Fatalf("executor %d pid=%d dir=%q", i, pids[i], dirs[i])
		}
		for j := 0; j < i; j++ {
			if pids[j] == pids[i] {
				t.Fatalf("executors share browser pid %d", pids[i])
			}
			if dirs[j] == dirs[i] {
				t.Fatalf("executors share profile dir %s", dirs[i])
			}
		}
		if !browserProcessAlive(pids[i]) {
			t.Fatalf("executor %d browser pid %d is not alive", i, pids[i])
		}
		if stat, err := os.Stat(dirs[i]); err != nil || !stat.IsDir() {
			t.Fatalf("executor %d profile dir %q: %v", i, dirs[i], err)
		}
	}

	// A localStorage marker written in browser A must not be visible to B.
	tabASet, err := execs[0].Open(ctx, browser.OpenRequest{OperationID: "audit-open-a-set", URL: srv.URL + "/set"})
	if err != nil {
		t.Fatalf("open A set page: %v", err)
	}
	snapASet, err := execs[0].Snapshot(ctx, browser.SnapshotRequest{TabID: tabASet.ID, Selector: "#state"})
	if err != nil {
		t.Fatalf("snapshot A set page: %v", err)
	}
	if !strings.Contains(snapASet.Tree, "marker:A") {
		t.Fatalf("A did not persist its marker:\n%s", snapASet.Tree)
	}

	tabB, err := execs[1].Open(ctx, browser.OpenRequest{OperationID: "audit-open-b-get", URL: srv.URL + "/get"})
	if err != nil {
		t.Fatalf("open B get page: %v", err)
	}
	snapB, err := execs[1].Snapshot(ctx, browser.SnapshotRequest{TabID: tabB.ID, Selector: "#state"})
	if err != nil {
		t.Fatalf("snapshot B get page: %v", err)
	}
	if strings.Contains(snapB.Tree, "marker:A") || !strings.Contains(snapB.Tree, "marker:") {
		t.Fatalf("B observed A's localStorage:\n%s", snapB.Tree)
	}

	tabAGet, err := execs[0].Open(ctx, browser.OpenRequest{OperationID: "audit-open-a-get", URL: srv.URL + "/get"})
	if err != nil {
		t.Fatalf("open A get page: %v", err)
	}
	snapAGet, err := execs[0].Snapshot(ctx, browser.SnapshotRequest{TabID: tabAGet.ID, Selector: "#state"})
	if err != nil {
		t.Fatalf("snapshot A get page: %v", err)
	}
	if !strings.Contains(snapAGet.Tree, "marker:A") {
		t.Fatalf("A lost its own localStorage:\n%s", snapAGet.Tree)
	}

	tabsA, err := execs[0].Tabs(ctx)
	if err != nil {
		t.Fatalf("tabs A: %v", err)
	}
	tabsB, err := execs[1].Tabs(ctx)
	if err != nil {
		t.Fatalf("tabs B: %v", err)
	}
	if len(tabsA) != 2 || len(tabsB) != 1 {
		t.Fatalf("tabs A=%d B=%d, want 2 and 1", len(tabsA), len(tabsB))
	}

	var shutdownWG sync.WaitGroup
	for i := range execs {
		shutdownWG.Add(1)
		go func(idx int) {
			defer shutdownWG.Done()
			execs[idx].Shutdown()
		}(i)
	}
	shutdownDone := make(chan struct{})
	go func() {
		shutdownWG.Wait()
		close(shutdownDone)
	}()
	select {
	case <-shutdownDone:
	case <-time.After(15 * time.Second):
		t.Fatal("concurrent Executor.Shutdown did not return within 15s")
	}
	deadline := time.Now().Add(5 * time.Second)
	for i := range execs {
		for browserProcessAlive(pids[i]) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if browserProcessAlive(pids[i]) {
			t.Fatalf("executor %d browser pid %d is still alive after shutdown", i, pids[i])
		}
		if _, err := os.Stat(dirs[i]); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("executor %d profile dir %q still exists after shutdown: %v", i, dirs[i], err)
		}
	}
}

func browserProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
