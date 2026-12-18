package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// LoadDotEnvFileValues reads an explicit credential/dotenv file into a
// key/value map without mutating the process environment or the process-wide
// credential source tracker. Missing or unreadable files return an error.
func LoadDotEnvFileValues(path string) (map[string]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("dotenv file path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("dotenv %s: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("dotenv %s: path is a directory", path)
	}
	file, ok := readDotEnvFile(path)
	if !ok {
		return nil, fmt.Errorf("dotenv %s: unreadable or invalid", path)
	}
	out := make(map[string]string, len(file.Values))
	for key, value := range file.Values {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[key] = value
	}
	return out, nil
}
