package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// LoadConfigFileSnapshot reads one explicit TOML configuration file with
// built-in defaults, without consulting process environment paths, user
// config locations, dotenv files, or the process-wide credential store.
// Credentials remain unresolved for the caller to pin from its own lookup.
func LoadConfigFileSnapshot(path string) (*Config, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("config file path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("config %s: path is a directory", path)
	}
	cfg := Default()
	meta, err := mergeFileSnapshot(cfg, path)
	if err != nil {
		return nil, err
	}
	if !meta.IsDefined("default_model") {
		cfg.DefaultModel = ""
	}
	if err := normalizeLoadedConfig(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
