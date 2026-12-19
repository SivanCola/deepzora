package skill

import "testing"

func TestSkipUserHomeConventionsDoesNotReadProcessHome(t *testing.T) {
	t.Setenv("HOME", "/sentinel-host-home")
	t.Setenv("USERPROFILE", "/sentinel-host-home")
	store := New(Options{
		DeepzoraHomeDir:         t.TempDir(),
		ProjectRoot:             t.TempDir(),
		SkipUserHomeConventions: true,
	})
	if store.homeDir != "" {
		t.Fatalf("instance skill store read process home: %q", store.homeDir)
	}
	injected := New(Options{
		DeepzoraHomeDir:         t.TempDir(),
		HomeDir:                 "/injected/home",
		ProjectRoot:             t.TempDir(),
		SkipUserHomeConventions: true,
	})
	if injected.homeDir != "/injected/home" {
		t.Fatalf("injected skill store home = %q", injected.homeDir)
	}
}
