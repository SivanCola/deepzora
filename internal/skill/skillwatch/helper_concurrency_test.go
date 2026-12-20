package skillwatch

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/testutil"
)

// Two host instances run real watcher helper subprocesses at the same time.
// Each helper must inherit only its instance environment, and closing both
// services concurrently must wait for both children to exit.
func TestConcurrentHelperServicesUseInstanceEnvAndExitCleanly(t *testing.T) {
	t.Setenv("DEEPZORA_WATCH_HOST_ONLY", "host-secret-marker")
	homeA, homeB := t.TempDir(), t.TempDir()
	rootA, rootB := t.TempDir(), t.TempDir()
	envA := func() []string {
		return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + homeA, "DEEPZORA_WATCH_INSTANCE=A"}
	}
	envB := func() []string {
		return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + homeB, "DEEPZORA_WATCH_INSTANCE=B"}
	}
	newService := func(env func() []string, started chan<- *execHelper) *Service {
		return NewService(Options{
			Stderr:      io.Discard,
			ForceHelper: true,
			ProcessEnv:  env,
			HelperCommand: func(ctx context.Context) (helperProcess, error) {
				proc, err := defaultHelperCommandWithEnv(ctx, env)
				if err != nil {
					return nil, err
				}
				if helper, ok := proc.(*execHelper); ok {
					started <- helper
				}
				return proc, nil
			},
		})
	}
	started := make(chan *execHelper, 4)
	svcA := newService(envA, started)
	svcB := newService(envB, started)

	svcA.Subscribe(rootA, 2, countingScope, flatHash, func(string) {})
	svcB.Subscribe(rootB, 2, countingScope, flatHash, func(string) {})
	testutil.WaitFor(t, "instance A helper registration", 5*time.Second, func() bool {
		return svcA.Diagnostics().PhysicalWatches == 1
	})
	testutil.WaitFor(t, "instance B helper registration", 5*time.Second, func() bool {
		return svcB.Diagnostics().PhysicalWatches == 1
	})

	helpers := map[string]*execHelper{}
	for i := 0; i < 2; i++ {
		select {
		case helper := <-started:
			env := strings.Join(helper.cmd.Env, "\n")
			switch {
			case strings.Contains(env, "DEEPZORA_WATCH_INSTANCE=A"):
				helpers["A"] = helper
			case strings.Contains(env, "DEEPZORA_WATCH_INSTANCE=B"):
				helpers["B"] = helper
			default:
				t.Fatalf("helper environment carried neither instance marker: %v", helper.cmd.Env)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("helper process did not start")
		}
	}
	if helpers["A"] == nil || helpers["B"] == nil {
		t.Fatalf("started helpers = %+v, want one for each instance", helpers)
	}
	for marker, helper := range helpers {
		env := strings.Join(helper.cmd.Env, "\n")
		if strings.Contains(env, "DEEPZORA_WATCH_HOST_ONLY=") {
			t.Fatalf("helper %s inherited host-only environment: %v", marker, helper.cmd.Env)
		}
		other := "DEEPZORA_WATCH_INSTANCE=B"
		if marker == "B" {
			other = "DEEPZORA_WATCH_INSTANCE=A"
		}
		if strings.Contains(env, other) {
			t.Fatalf("helper %s inherited the sibling instance environment: %v", marker, helper.cmd.Env)
		}
		if helper.cmd.Process == nil || helper.cmd.Process.Pid == 0 {
			t.Fatalf("helper %s has no live process", marker)
		}
	}
	if helpers["A"].cmd.Process.Pid == helpers["B"].cmd.Process.Pid {
		t.Fatal("both instances shared one helper process")
	}

	if err := os.WriteFile(filepath.Join(rootA, "SKILL.md"), []byte("---\nname: a\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.WaitFor(t, "instance A helper event", 5*time.Second, func() bool {
		return svcA.Diagnostics().EventsReceived >= 1
	})
	if got := svcB.Diagnostics().EventsReceived; got != 0 {
		t.Fatalf("instance B received %d events from instance A's root", got)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, svc := range []*Service{svcA, svcB} {
		wg.Add(1)
		go func(s *Service) {
			defer wg.Done()
			errs <- s.Close()
		}(svc)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	}
	for marker, helper := range helpers {
		if helper.cmd.ProcessState == nil {
			t.Fatalf("helper %s still running after concurrent Close", marker)
		}
	}
}
