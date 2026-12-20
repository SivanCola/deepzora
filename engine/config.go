package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
)

func normalizePermissionMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "workspace-write", "auto":
		return "workspace-write", nil
	case "read-only", "ask", "dontask", "dont-ask", "plan":
		return "read-only", nil
	case "danger-full-access", "yolo", "bypasspermissions", "bypass-permissions", "accept-edits":
		return "danger-full-access", nil
	default:
		return "", fmt.Errorf("engine: unknown permission mode %q", mode)
	}
}

func boolPtr(v bool) *bool { return &v }

// buildEngineConfig converts public Options into an immutable config snapshot.
// Each call returns a fresh value so concurrent sessions never share mutable
// boot-time credential state.
func buildEngineConfig(opts Options) (*config.Config, string, error) {
	var cfg *config.Config
	if strings.TrimSpace(opts.ConfigPath) != "" {
		loaded, err := config.LoadConfigFileSnapshot(opts.ConfigPath)
		if err != nil {
			return nil, "", err
		}
		cfg = loaded
	} else {
		cfg = config.Default()
	}
	if strings.TrimSpace(opts.SystemPrompt) != "" {
		cfg.Agent.SystemPrompt = opts.SystemPrompt
	}
	// SDK engines do not probe host tools/environment by default; hosts can
	// still configure environment behavior through their own assembly later.
	cfg.Environment.Enabled = boolPtr(false)
	for _, id := range opts.DisabledModules {
		switch strings.ToLower(strings.TrimSpace(id)) {
		case "coding":
			cfg.Modules.Coding = boolPtr(false)
		case "browser":
			cfg.Modules.Browser = boolPtr(false)
		case "team":
			cfg.Modules.Team = boolPtr(false)
		case "scheduler":
			cfg.Modules.Scheduler = boolPtr(false)
		case "bots":
			cfg.Modules.Bots = boolPtr(false)
		default:
			return nil, "", fmt.Errorf("engine: unknown disabled module %q", id)
		}
	}
	if len(opts.PermissionAsk) > 0 {
		cfg.Permissions.Ask = append([]string(nil), opts.PermissionAsk...)
	}
	if len(opts.PermissionDeny) > 0 {
		cfg.Permissions.Deny = append([]string(nil), opts.PermissionDeny...)
	}
	if len(opts.PermissionAllow) > 0 {
		cfg.Permissions.Allow = append([]string(nil), opts.PermissionAllow...)
	}
	dotEnv, err := loadEngineDotEnv(opts.DataDir)
	if err != nil {
		return nil, "", err
	}
	// Provider credentials keep the documented process-environment fallback,
	// while general ${VAR} expansion is scoped to Options.LookupEnv and this
	// instance's DataDir/.env so host secrets never leak into plugin/skill paths.
	credentialLookup := func(name string) string {
		if opts.LookupEnv != nil {
			if value := strings.TrimSpace(opts.LookupEnv(name)); value != "" {
				return value
			}
			return strings.TrimSpace(dotEnv[name])
		}
		if value := strings.TrimSpace(dotEnv[name]); value != "" {
			return value
		}
		return strings.TrimSpace(os.Getenv(name))
	}
	expansionLookup := func(name string) string {
		if opts.LookupEnv != nil {
			if value := strings.TrimSpace(opts.LookupEnv(name)); value != "" {
				return value
			}
		}
		return strings.TrimSpace(dotEnv[name])
	}
	entries := make([]config.ProviderEntry, 0, len(cfg.Providers)+len(opts.Providers))
	index := map[string]int{}
	fileProviders := cfg.Providers
	if strings.TrimSpace(opts.ConfigPath) == "" {
		fileProviders = nil
	}
	for _, existing := range fileProviders {
		entry := pinEngineProviderCredential(existing, credentialLookup)
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			return nil, "", errors.New("engine: config provider name is required")
		}
		if _, dup := index[name]; dup {
			return nil, "", fmt.Errorf("engine: duplicate provider name %q in config file", name)
		}
		index[name] = len(entries)
		entries = append(entries, entry)
	}
	seenExplicit := map[string]bool{}
	for i, p := range opts.Providers {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = fmt.Sprintf("provider%d", i+1)
		}
		if seenExplicit[name] {
			return nil, "", fmt.Errorf("engine: duplicate provider name %q", name)
		}
		seenExplicit[name] = true
		kind := strings.TrimSpace(p.Kind)
		if kind == "" {
			kind = "openai"
		}
		model := strings.TrimSpace(p.Model)
		if model == "" {
			return nil, "", fmt.Errorf("engine: provider %q requires Model", name)
		}
		baseURL := strings.TrimSpace(p.BaseURL)
		if baseURL == "" {
			return nil, "", fmt.Errorf("engine: provider %q requires BaseURL", name)
		}
		key := strings.TrimSpace(p.APIKey)
		if key == "" && strings.TrimSpace(p.APIKeyEnv) != "" {
			key = strings.TrimSpace(credentialLookup(p.APIKeyEnv))
		}
		entry := config.ProviderEntry{
			Name: name, Kind: kind, BaseURL: baseURL, RequestURL: strings.TrimSpace(p.RequestURL),
			Models: []string{model}, Model: model, Default: model,
			APIKeyEnv: strings.TrimSpace(p.APIKeyEnv), Headers: cloneHeaders(p.Headers),
			ContextWindow: p.ContextWindow, MaxOutputTokens: p.MaxOutputTokens,
			Thinking: strings.TrimSpace(p.Thinking), Effort: strings.TrimSpace(p.Effort),
			AuthHeader: p.AuthHeader, NoProxy: p.NoProxy,
		}
		if key != "" {
			entry = entry.WithAPIKeyForProbe(key)
		} else {
			// Never fall back to the process user's global ~/.deepzora/.env;
			// an SDK instance only uses credentials the host supplied.
			entry.APIKeyEnv = ""
		}
		if at, exists := index[name]; exists {
			entries[at] = entry
		} else {
			index[name] = len(entries)
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return nil, "", errors.New("engine: at least one Provider or ConfigPath provider is required")
	}
	cfg.Providers = entries
	ref := strings.TrimSpace(opts.Model)
	if ref == "" && strings.TrimSpace(opts.ConfigPath) != "" {
		ref = strings.TrimSpace(cfg.DefaultModel)
	}
	if ref == "" {
		first := entries[0]
		model := first.Model
		if model == "" && len(first.Models) > 0 {
			model = first.Default
			if model == "" {
				model = first.Models[0]
			}
		}
		ref = first.Name + "/" + model
	}
	resolved, ok := cfg.ResolveModel(ref)
	if !ok {
		return nil, "", fmt.Errorf("engine: model %q is not configured", ref)
	}
	cfg.DefaultModel = resolved.Name + "/" + resolved.Model
	cfg.SetExpansionLookup(expansionLookup)
	return cfg, cfg.DefaultModel, nil
}

func loadEngineDotEnv(dataDir string) (map[string]string, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, nil
	}
	path := filepath.Join(dataDir, ".env")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("engine: dotenv: %w", err)
	}
	values, err := config.LoadDotEnvFileValues(path)
	if err != nil {
		return nil, err
	}
	return values, nil
}

func pinEngineProviderCredential(entry config.ProviderEntry, lookup func(string) string) config.ProviderEntry {
	key := ""
	if env := strings.TrimSpace(entry.APIKeyEnv); env != "" {
		key = strings.TrimSpace(lookup(env))
	}
	if key != "" {
		return entry.WithAPIKeyForProbe(key)
	}
	// Never fall back to the process user's global ~/.deepzora/.env; an SDK
	// instance only uses credentials the host supplied.
	entry.APIKeyEnv = ""
	return entry
}

func cloneHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
