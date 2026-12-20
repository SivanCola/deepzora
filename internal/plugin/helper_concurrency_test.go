package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/tool"
)

// TestConcurrentStdioHostsIsolateProcessesAndExitCleanly audits the WP-04
// auxiliary-process boundary for MCP stdio helpers: two independent Host
// instances spawn real helper subprocesses at the same time, exchange tool
// calls and prompts without leaking processes, environment labels, counters or
// events across instances, then close concurrently and reap both children.
func TestConcurrentStdioHostsIsolateProcessesAndExitCleanly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	type instance struct {
		name       string
		label      string
		stateDir   string
		pidFile    string
		startCount string
		callCount  string
	}
	instances := make([]instance, 2)
	for i, name := range []string{"alpha", "beta"} {
		dir := t.TempDir()
		instances[i] = instance{
			name:       name,
			label:      name + "-instance-env",
			stateDir:   filepath.Join(dir, "state"),
			pidFile:    filepath.Join(dir, "pid"),
			startCount: filepath.Join(dir, "starts"),
			callCount:  filepath.Join(dir, "calls"),
		}
	}

	specs := make([]Spec, len(instances))
	for i, inst := range instances {
		specs[i] = Spec{
			Name:     inst.name,
			Command:  os.Args[0],
			Args:     []string{"-test.run=TestHelperProcess", "--"},
			StateDir: inst.stateDir,
			Env: map[string]string{
				"GO_WANT_HELPER_PROCESS":     "1",
				"GO_WANT_HELPER_PROMPTS":     "1",
				"GO_WANT_HELPER_LABEL":       inst.label,
				"GO_WANT_HELPER_PID_FILE":    inst.pidFile,
				"GO_WANT_HELPER_START_COUNT": inst.startCount,
				"GO_WANT_HELPER_CALL_COUNT":  inst.callCount,
			},
		}
	}

	type startResult struct {
		host  *Host
		tools []tool.Tool
		err   error
	}
	started := make([]startResult, len(specs))
	var startWG sync.WaitGroup
	for i := range specs {
		startWG.Add(1)
		go func(idx int) {
			defer startWG.Done()
			host, tools, err := StartAll(ctx, []Spec{specs[idx]})
			started[idx] = startResult{host: host, tools: tools, err: err}
		}(i)
	}
	startWG.Wait()

	for i, res := range started {
		if res.err != nil {
			t.Fatalf("%s StartAll: %v", instances[i].name, res.err)
		}
		if res.host == nil {
			t.Fatalf("%s StartAll returned nil host", instances[i].name)
		}
		t.Cleanup(res.host.Close)
	}

	// Each instance must own a distinct live child process.
	pids := make([]int, len(instances))
	for i, inst := range instances {
		body, err := os.ReadFile(inst.pidFile)
		if err != nil {
			t.Fatalf("%s read pid file: %v", inst.name, err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(body)))
		if err != nil || pid <= 0 {
			t.Fatalf("%s pid file = %q", inst.name, body)
		}
		pids[i] = pid
		for j := 0; j < i; j++ {
			if pids[j] == pid {
				t.Fatalf("%s and %s share helper pid %d", instances[j].name, inst.name, pid)
			}
		}
		if !helperProcessAlive(pid) {
			t.Fatalf("%s helper pid %d should be running after StartAll", inst.name, pid)
		}
	}

	// Each host namespaces only its own server's tools.
	echoTools := make([]tool.Tool, len(instances))
	for i, res := range started {
		other := instances[1-i].name
		for _, toolImpl := range res.tools {
			if strings.HasPrefix(toolImpl.Name(), "mcp__"+other+"__") {
				t.Fatalf("%s host exposed %s tool %q", instances[i].name, other, toolImpl.Name())
			}
		}
		echoTools[i] = findToolByName(res.tools, "mcp__"+instances[i].name+"__echo")
		if echoTools[i] == nil {
			t.Fatalf("%s echo tool missing from %v", instances[i].name, toolNames(res.tools))
		}
	}

	// Concurrent calls must be answered by the matching instance (label and
	// counters prove no process or environment crossed over).
	const callsPerInstance = 6
	errCh := make(chan error, len(instances)*callsPerInstance)
	var callWG sync.WaitGroup
	for i := range instances {
		for n := 0; n < callsPerInstance; n++ {
			callWG.Add(1)
			go func(idx, seq int) {
				defer callWG.Done()
				msg := fmt.Sprintf("%s-%d", instances[idx].name, seq)
				out, err := echoTools[idx].Execute(ctx, json.RawMessage(fmt.Sprintf(`{"msg":%q,"z":"ok"}`, msg)))
				if err != nil {
					errCh <- fmt.Errorf("%s call %d: %w", instances[idx].name, seq, err)
					return
				}
				want := instances[idx].label + ": echo: " + msg
				if out != want {
					errCh <- fmt.Errorf("%s call %d result = %q, want %q", instances[idx].name, seq, out, want)
				}
			}(i, n)
		}
	}
	callWG.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	for _, inst := range instances {
		if got := readHelperCounter(t, inst.startCount); got != 1 {
			t.Fatalf("%s helper starts = %d, want 1", inst.name, got)
		}
		if got := readHelperCounter(t, inst.callCount); got != callsPerInstance {
			t.Fatalf("%s tool calls = %d, want %d", inst.name, got, callsPerInstance)
		}
	}

	// Phase B surface events must stay on the owning host's sink.
	type sinkCapture struct {
		mu     sync.Mutex
		events []event.Event
	}
	captures := make([]*sinkCapture, len(instances))
	for i := range instances {
		captures[i] = &sinkCapture{}
		idx := i
		started[idx].host.StartPhaseB(ctx, event.FuncSink(func(e event.Event) {
			captures[idx].mu.Lock()
			captures[idx].events = append(captures[idx].events, e)
			captures[idx].mu.Unlock()
		}))
	}
	for i, inst := range instances {
		other := instances[1-i].name
		deadline := time.Now().Add(5 * time.Second)
		var got []event.Event
		for {
			captures[i].mu.Lock()
			got = append([]event.Event(nil), captures[i].events...)
			captures[i].mu.Unlock()
			if len(got) > 0 || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(got) != 1 {
			t.Fatalf("%s sink events = %d (%+v), want 1 prompts-ready event", inst.name, len(got), got)
		}
		if got[0].Kind != event.MCPSurfaceReady || !strings.HasPrefix(got[0].Text, inst.name+": prompts ready") {
			t.Fatalf("%s event = %+v", inst.name, got[0])
		}
		if strings.Contains(got[0].Text, other) {
			t.Fatalf("%s event crossed instances: %+v", inst.name, got[0])
		}
		prompts := started[i].host.Prompts()
		if len(prompts) != 1 || prompts[0].Raw != "hello" {
			t.Fatalf("%s prompts = %+v, want one hello", inst.name, prompts)
		}
	}

	// Concurrent shutdown must return promptly and reap both helpers.
	closeDone := make(chan struct{})
	go func() {
		var closeWG sync.WaitGroup
		for i := range started {
			closeWG.Add(1)
			go func(idx int) {
				defer closeWG.Done()
				started[idx].host.Close()
			}(i)
		}
		closeWG.Wait()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent Host.Close did not return within 10s")
	}
	deadline := time.Now().Add(5 * time.Second)
	for i, inst := range instances {
		for helperProcessAlive(pids[i]) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if helperProcessAlive(pids[i]) {
			t.Fatalf("%s helper pid %d still alive after concurrent Close", inst.name, pids[i])
		}
	}
}
