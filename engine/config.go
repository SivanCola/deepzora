package engine

import (
	"errors"
	"fmt"
	"os"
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

// buildEngineConfig converts public Options into an immutable internal config
// snapshot. Each call returns a fresh value so concurrent sessions never share
// mutable boot-time credential state.
func buildEngineConfig(opts Options) (*config.Config, string, error) {
	if len(opts.Providers) == 0 {
		return nil, "", errors.New("engine: at least one Provider is required")
	}
	cfg := config.Default()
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
	entries := make([]config.ProviderEntry, 0, len(opts.Providers))
	seen := map[string]bool{}
	for i, p := range opts.Providers {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = fmt.Sprintf("provider%d", i+1)
		}
		if seen[name] {
			return nil, "", fmt.Errorf("engine: duplicate provider name %q", name)
		}
		seen[name] = true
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
			lookup := opts.LookupEnv
			if lookup == nil {
				lookup = os.Getenv
			}
			key = strings.TrimSpace(lookup(p.APIKeyEnv))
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
		entries = append(entries, entry)
	}
	cfg.Providers = entries
	ref := strings.TrimSpace(opts.Model)
	if ref == "" {
		ref = entries[0].Name + "/" + entries[0].Models[0]
	}
	resolved, ok := cfg.ResolveModel(ref)
	if !ok {
		return nil, "", fmt.Errorf("engine: model %q is not configured", ref)
	}
	cfg.DefaultModel = resolved.Name + "/" + resolved.Model
	return cfg, cfg.DefaultModel, nil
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
