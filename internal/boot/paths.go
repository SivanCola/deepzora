package boot

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/config"
)

// Instance path helpers keep legacy callers on the process-wide config paths
// while letting an embedded engine bind all storage to its own root.

func (opts Options) homeDir() string {
	if opts.Paths != nil && opts.Paths.HomeDir != "" {
		return opts.Paths.HomeDir
	}
	return config.DeepzoraHomeDir()
}

// userHomeDir resolves the host user's filesystem home for write-directory
// normalization and persistence without letting embedded instances read the
// process environment. Legacy (Paths == nil) callers keep os.UserHomeDir as the
// fallback; embedded instances require an explicit LookupEnv injection.
func (opts Options) userHomeDir() string {
	if opts.LookupEnv != nil {
		return userHomeDirFromLookup(opts.LookupEnv)
	}
	if opts.Paths != nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	return home
}

func userHomeDirFromLookup(lookup func(string) string) string {
	if lookup == nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		if home := strings.TrimSpace(lookup("USERPROFILE")); home != "" {
			return home
		}
		drive := strings.TrimSpace(lookup("HOMEDRIVE"))
		path := strings.TrimSpace(lookup("HOMEPATH"))
		if drive != "" || path != "" {
			return drive + path
		}
		return strings.TrimSpace(lookup("HOME"))
	}
	return strings.TrimSpace(lookup("HOME"))
}

func (opts Options) stateDir() string {
	if opts.Paths != nil && opts.Paths.StateDir != "" {
		return opts.Paths.StateDir
	}
	return config.MemoryUserDir()
}

func (opts Options) cacheDir() string {
	if opts.Paths != nil && opts.Paths.CacheDir != "" {
		return opts.Paths.CacheDir
	}
	return config.CacheDir()
}

func (opts Options) sessionDir() string {
	if opts.Paths != nil && opts.Paths.SessionDir != "" {
		return opts.Paths.SessionDir
	}
	return config.SessionDir()
}

func (opts Options) statsDir() string {
	if opts.Paths != nil && opts.Paths.StatsDir != "" {
		return opts.Paths.StatsDir
	}
	return config.StatsDir()
}

func (opts Options) memoryDir() string {
	if opts.Paths != nil && opts.Paths.MemoryDir != "" {
		return opts.Paths.MemoryDir
	}
	return config.MemoryUserDir()
}

func (opts Options) archiveDir() string {
	if opts.Paths != nil && opts.Paths.ArchiveDir != "" {
		return opts.Paths.ArchiveDir
	}
	return config.ArchiveDir()
}

func (opts Options) credentialsPath() string {
	if opts.Paths != nil && opts.Paths.CredentialsPath != "" {
		return opts.Paths.CredentialsPath
	}
	return config.UserCredentialsPath()
}

func (opts Options) missingReasoningWarnStateDir() string {
	if opts.Paths != nil {
		return opts.Paths.MissingReasoningWarnStateDir()
	}
	return config.MissingReasoningWarnStateDir()
}

func (opts Options) managedConfigPaths() []string {
	if opts.Paths != nil && opts.Paths.ConfigPath != "" {
		return []string{opts.Paths.ConfigPath}
	}
	return config.DeepzoraManagedConfigPaths()
}

func (opts Options) userConfigPath() string {
	if opts.Paths != nil && opts.Paths.ConfigPath != "" {
		return opts.Paths.ConfigPath
	}
	return config.UserConfigPath()
}

func (opts Options) credentialRevision() string {
	if opts.Paths != nil {
		return config.CredentialsRevisionAt(opts.credentialsPath())
	}
	return config.CredentialStoreRevision()
}

// expansionLookup resolves ${VAR} placeholders in an instance configuration.
// Embedded instances use the host-injected LookupEnv and their own .env, never
// the host process environment. Legacy callers keep their existing behavior.
func (opts Options) expansionLookup() (func(string) string, error) {
	if opts.Paths == nil {
		return opts.LookupEnv, nil
	}
	var dotEnv map[string]string
	if path := strings.TrimSpace(opts.credentialsPath()); path != "" {
		if _, err := os.Stat(path); err == nil {
			values, loadErr := config.LoadDotEnvFileValues(path)
			if loadErr != nil {
				return nil, loadErr
			}
			dotEnv = values
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	base := opts.LookupEnv
	return func(name string) string {
		if base != nil {
			if value := strings.TrimSpace(base(name)); value != "" {
				return value
			}
		}
		return strings.TrimSpace(dotEnv[name])
	}, nil
}

func (opts Options) toolLookupEnv() func(string) string {
	if opts.LookupEnv != nil {
		return opts.LookupEnv
	}
	if opts.Paths != nil {
		return func(string) string { return "" }
	}
	return nil
}

func (opts Options) modelCapabilityResolver() *config.ModelCapabilityResolver {
	if opts.Paths != nil {
		return config.NewModelCapabilityResolverAt(opts.cacheDir(), opts.credentialRevision())
	}
	return config.NewModelCapabilityResolver()
}

func (opts Options) agentPresetDirs(root string) agentpreset.Dirs {
	dirs := agentpreset.Dirs{Project: filepath.Join(root, ".deepzora", "presets")}
	if home := opts.homeDir(); home != "" {
		dirs.User = filepath.Join(home, "presets")
	}
	return dirs
}
