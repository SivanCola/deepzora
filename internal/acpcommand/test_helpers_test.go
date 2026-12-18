package acpcommand

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/session"
)

func approveWorkspace(t *testing.T, dir string) {
	t.Helper()
	_, _ = config.ApproveWorkspacePrograms(dir)
}

func isolateCLIConfigHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Cleanup(closeTestSessionServices)
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", "")
	if err := os.Unsetenv("DEEPZORA_HOME"); err != nil {
		t.Fatalf("unset DEEPZORA_HOME: %v", err)
	}
	t.Setenv("DEEPZORA_CREDENTIALS_STORE", "file")
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	t.Chdir(t.TempDir())
	return home
}

func closeTestSessionServices() {
	cliSessionServices.Lock()
	services := cliSessionServices.byRoot
	cliSessionServices.byRoot = map[string]*session.Service{}
	cliSessionServices.Unlock()
	for _, service := range services {
		_ = service.Shutdown(context.Background())
	}
}

func ownTestController(t testing.TB, controller *control.Controller) {
	t.Helper()
	t.Cleanup(func() {
		controller.Close()
		<-controller.Closed()
	})
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
