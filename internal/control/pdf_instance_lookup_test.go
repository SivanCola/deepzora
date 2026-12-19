package control

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPDFExtractionResolvesToolThroughInstanceEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture is POSIX-only")
	}
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "pdftotext"), []byte("#!/bin/sh\necho host-pdf\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	instanceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(instanceDir, "pdftotext"), []byte("#!/bin/sh\necho instance-pdf\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := extractPDFTextDefaultEnv("dummy.pdf", func() []string {
		return []string{"PATH=" + instanceDir}
	})
	if err != nil {
		t.Fatalf("instance PDF extraction: %v", err)
	}
	if result.tool != "pdftotext" || strings.TrimSpace(result.text) != "instance-pdf" {
		t.Fatalf("instance PDF result = %+v, want instance pdftotext", result)
	}
	legacy, err := extractPDFTextDefaultEnv("dummy.pdf", nil)
	if err != nil || legacy.tool != "pdftotext" || strings.TrimSpace(legacy.text) != "host-pdf" {
		t.Fatalf("legacy PDF result = %+v, %v, want host pdftotext", legacy, err)
	}
}
