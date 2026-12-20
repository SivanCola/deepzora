package service

import (
	"os"
	"strings"
	"testing"
)

// TestLegacyUpgradeRunsBeforeCrashCaptureWritesHome pins the pre-shell order:
// crash capture creates crash-fatal files under the target home, so a first
// desktop start must run the legacy upgrade before those writes or the unowned
// non-empty target guard would reject the migration.
func TestLegacyUpgradeRunsBeforeCrashCaptureWritesHome(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	upgrade := strings.Index(text, "runLegacyUpgradeBeforeShell()")
	capture := strings.Index(text, "capturePreviousFatalCrash()")
	install := strings.Index(text, "installFatalCrashOutput()")
	host := strings.Index(text, "exitIfHostLaunchMode(os.Args[1:])")
	if upgrade < 0 || capture < 0 || install < 0 || host < 0 {
		t.Fatalf("main.go startup order anchors missing: upgrade=%d capture=%d install=%d host=%d", upgrade, capture, install, host)
	}
	if upgrade > capture || upgrade > install || upgrade > host {
		t.Fatalf("legacy upgrade must run before crash capture and host launch: upgrade=%d capture=%d install=%d host=%d", upgrade, capture, install, host)
	}
}
