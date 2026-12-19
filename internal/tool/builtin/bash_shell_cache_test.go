package builtin

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestBashShellPATHCacheKeyIncludesPolicyEnvironment(t *testing.T) {
	t.Setenv("WP04_BASH_CACHE_TOKEN", "secret")
	policyA := &secrets.Policy{CredentialEnvKeys: []string{"WP04_BASH_CACHE_TOKEN"}}
	policyB := &secrets.Policy{CredentialEnvKeys: []string{"WP04_OTHER_TOKEN"}}
	a := bashShellPATHCacheKey("/bin/sh", policyA)
	b := bashShellPATHCacheKey("/bin/sh", policyB)
	if a == b {
		t.Fatal("bash shell PATH cache key ignored differing instance secret policies")
	}
	if bashShellPATHCacheKey("/bin/sh", nil) != "/bin/sh" {
		t.Fatal("legacy bash shell PATH cache key changed")
	}
}
