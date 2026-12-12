package cli

import (
	"strings"
	"testing"

	"deepzora/internal/i18n"
)

func TestRetiredSelfUpdateCommands(t *testing.T) {
	isolateCLIConfigHome(t)
	root := cliCompletionRootSpec()
	for _, command := range []string{"upgrade", "update"} {
		if completionRegistryKnowsRootToken(&root, command) {
			t.Fatalf("%s must not be offered in shell completion", command)
		}
		for _, args := range [][]string{{command}, {command, "--force"}, {command, "--check"}, {command, "--channel", "stable"}} {
			stdout, stderr := captureCLIOutput(t, func() {
				if code := Run(args, "v0.0.11"); code != 2 {
					t.Fatalf("Run(%q) = %d, want unsupported command", args, code)
				}
			})
			if stdout != "" || strings.TrimSpace(stderr) != i18n.M.UpgradeRetired || !strings.Contains(stderr, "Deepzora") {
				t.Fatalf("Run(%q) must only explain how to update Desktop, got %q / %q", args, stdout, stderr)
			}
		}
	}
}
