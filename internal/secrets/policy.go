package secrets

import (
	"os"
	"strings"

	"github.com/SivanCola/deepzora/internal/localeenv"
)

// Policy is an instance-scoped view of the subprocess-environment and
// sensitive-file protections. Unlike the package-level Set/Register helpers it
// does not mutate process state, so engines with different configuration can
// coexist in one process.
type Policy struct {
	FilterSubprocessEnv  bool
	ProtectSensitiveFiles bool
	CredentialEnvKeys    []string
}

// NewPolicy builds an instance policy from one engine's resolved configuration.
func NewPolicy(filterSubprocessEnv, protectSensitiveFiles bool, credentialEnvKeys []string) *Policy {
	return &Policy{
		FilterSubprocessEnv:  filterSubprocessEnv,
		ProtectSensitiveFiles: protectSensitiveFiles,
		CredentialEnvKeys:    append([]string(nil), credentialEnvKeys...),
	}
}

// FiltersSubprocessEnv reports whether credential-like inherited variables are
// stripped for subprocesses of this instance.
func (p *Policy) FiltersSubprocessEnv() bool { return p != nil && p.FilterSubprocessEnv }

// ProtectsSensitiveFiles reports whether this instance's readers apply the
// built-in credential path denylist.
func (p *Policy) ProtectsSensitiveFiles() bool { return p != nil && p.ProtectSensitiveFiles }

// ProcessEnv returns the environment for subprocesses launched under this
// instance policy. Keys from this instance's credential store are always
// removed; other credential-like inherited variables are removed only when the
// instance enabled FilterSubprocessEnv. Keys registered by other instances are
// neither consulted nor exposed.
func (p *Policy) ProcessEnv() []string {
	env := localeenv.DefaultUTF8(os.Environ())
	if p == nil {
		return env
	}
	registered := make(map[string]struct{}, len(p.CredentialEnvKeys))
	for _, key := range p.CredentialEnvKeys {
		if key = credentialEnvKey(key); key != "" {
			registered[key] = struct{}{}
		}
	}
	out := env[:0]
	for _, item := range env {
		key, _, ok := strings.Cut(item, "=")
		if ok {
			upper := strings.ToUpper(strings.TrimSpace(key))
			if _, strip := registered[upper]; strip {
				continue
			}
			if p.FilterSubprocessEnv && EnvKeySensitive(key) {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}
