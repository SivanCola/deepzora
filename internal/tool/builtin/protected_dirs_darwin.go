//go:build darwin

package builtin

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/secrets"
)

// macOS TCC-protected user dirs: an opendir trips a privacy consent prompt
// ("wants to access Apple Music / media library"), so recursive glob/grep prune
// them. Matched by absolute path, not basename, so a project's own dir is safe.
func protectedDirsForHome(home string) map[string]bool {
	home = strings.TrimSpace(home)
	if home == "" {
		return nil
	}
	m := make(map[string]bool, 4)
	for _, d := range []string{"Music", "Pictures", "Movies", "Library"} {
		m[filepath.Clean(filepath.Join(home, d))] = true
	}
	return m
}

var protectedDirs = func() map[string]bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return protectedDirsForHome(home)
}()

func isProtectedDir(abs string) bool { return protectedDirs[filepath.Clean(abs)] }

// isProtectedDirFor uses the instance-injected host home when present. An
// injected empty home fails closed without reading the process environment;
// a legacy policy without an injected home keeps the process-home map.
func isProtectedDirFor(abs string, policy *secrets.Policy) bool {
	if policy == nil || !policy.HostHomeInjected {
		return isProtectedDir(abs)
	}
	home := strings.TrimSpace(policy.UserHomeDir)
	if home == "" {
		return false
	}
	return protectedDirsForHome(home)[filepath.Clean(abs)]
}
