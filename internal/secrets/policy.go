package secrets

import (
	"context"
	"os"
	"strings"

	"github.com/SivanCola/deepzora/internal/localeenv"
	"github.com/SivanCola/deepzora/internal/pathidentity"
	"slices"
)

// Policy is an instance-scoped view of the subprocess-environment and
// sensitive-file protections. Unlike the package-level Set/Register helpers it
// does not mutate process state, so engines with different configuration can
// coexist in one process.
type Policy struct {
	FilterSubprocessEnv   bool
	ProtectSensitiveFiles bool
	CredentialEnvKeys     []string
	// HostSecretPaths are extra host-owned namespaces protected for this
	// instance in addition to the process-wide host registry.
	HostSecretPaths []string
	// CredentialPath is this instance's credential file path. Instance-scoped
	// callers use it instead of resolving the process-wide user credential path.
	CredentialPath string
	// UserHomeDir is the host user's home directory injected for this instance's
	// safety denylists (sensitive credential paths, macOS protected dirs).
	UserHomeDir string
	// HostHomeInjected distinguishes an instance-injected home (possibly empty,
	// which fails closed instead of reading the process environment) from legacy
	// policies that still resolve os.UserHomeDir.
	HostHomeInjected bool
}

// NewPolicy builds an instance policy from one engine's resolved configuration.
func NewPolicy(filterSubprocessEnv, protectSensitiveFiles bool, credentialEnvKeys []string) *Policy {
	return &Policy{
		FilterSubprocessEnv:   filterSubprocessEnv,
		ProtectSensitiveFiles: protectSensitiveFiles,
		CredentialEnvKeys:     append([]string(nil), credentialEnvKeys...),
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

type policyContextKey struct{}

// WithPolicy attaches an instance policy to ctx for subprocess helpers that
// only receive a context (for example gitcmd).
func WithPolicy(ctx context.Context, policy *Policy) context.Context {
	if policy == nil {
		return ctx
	}
	return context.WithValue(ctx, policyContextKey{}, policy)
}

// PolicyFromContext returns the instance policy attached to ctx, or nil.
func PolicyFromContext(ctx context.Context) *Policy {
	if ctx == nil {
		return nil
	}
	policy, _ := ctx.Value(policyContextKey{}).(*Policy)
	return policy
}

// AddHostSecretPaths resolves and appends host-owned secret namespaces to this
// instance policy. Existing process-wide registrations remain as a fallback.
func (p *Policy) AddHostSecretPaths(paths ...string) {
	if p == nil {
		return
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		resolved, err := pathidentity.Resolve(path, pathidentity.Options{FollowLeaf: true})
		if err != nil || slices.Contains(p.HostSecretPaths, resolved.PhysicalPath) {
			continue
		}
		p.HostSecretPaths = append(p.HostSecretPaths, resolved.PhysicalPath)
	}
}

// HostSecretPath reports whether path is inside one of this policy's protected
// host namespaces. A non-nil policy never consults the process-wide registry,
// so independent engines keep separate protection boundaries.
func (p *Policy) HostSecretPath(path string) bool {
	if p == nil {
		return HostSecretPath(path)
	}
	return hostSecretPathIn(p.HostSecretPaths, path)
}

// HostSecretTree reports overlap with this policy's protected host namespaces.
// A non-nil policy never consults the process-wide registry.
func (p *Policy) HostSecretTree(path string) bool {
	if p == nil {
		return HostSecretTree(path)
	}
	return hostSecretTreeIn(p.HostSecretPaths, path)
}
