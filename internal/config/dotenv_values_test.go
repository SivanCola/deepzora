package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvFileValuesDoesNotMutateProcessEnvironment(t *testing.T) {
	const key = "SDK_DOTENV_FILE_TEST_KEY_456"
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(key+"=from-file\nOTHER=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	values, err := LoadDotEnvFileValues(path)
	if err != nil {
		t.Fatalf("LoadDotEnvFileValues: %v", err)
	}
	if values[key] != "from-file" || values["OTHER"] != "value" {
		t.Fatalf("values = %v", values)
	}
	if os.Getenv(key) != "" {
		t.Fatalf("process environment mutated for %s", key)
	}
	if _, err := LoadDotEnvFileValues(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing dotenv succeeded")
	}
}
