package engine

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// TestPublicDependenciesExcludeHostAndOptionalModules enforces the WP-03
// dependency boundary for the importable engine package.
func TestPublicDependenciesExcludeHostAndOptionalModules(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-json", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	const module = "github.com/SivanCola/deepzora/"
	forbidden := []string{"internal/cli", "desktop", "internal/team", "internal/teamroster", "internal/browser", "internal/botcredentials"}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var pkg struct {
			ImportPath    string
			EmbedPatterns []string
		}
		if err := dec.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		rel := strings.TrimPrefix(pkg.ImportPath, module)
		for _, prefix := range forbidden {
			if rel == prefix || strings.HasPrefix(rel, prefix+"/") {
				t.Errorf("engine depends on forbidden package %s", pkg.ImportPath)
			}
		}
		for _, pattern := range pkg.EmbedPatterns {
			if strings.Contains(pattern, "frontend/dist") {
				t.Errorf("engine embeds Web assets via %s (%s)", pkg.ImportPath, pattern)
			}
		}
	}
}
