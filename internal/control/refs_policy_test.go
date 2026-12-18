package control

import (
	"strings"
	"testing"
)

func TestPDFTextCommandUsesInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_PDF_POLICY_TOKEN", "inherit")
	out, _, err := runPDFTextCommandEnv("/bin/sh", []string{"-c", `printf '%s' "${DEEPZORA_PDF_POLICY_TOKEN:-none}"`}, func() []string {
		return []string{"PATH=/usr/bin:/bin"}
	})
	if err != nil {
		t.Fatalf("runPDFTextCommandEnv: %v", err)
	}
	if strings.TrimSpace(out) != "none" {
		t.Fatalf("PDF extractor inherited token: %q", out)
	}
	legacy, _, err := runPDFTextCommandEnv("/bin/sh", []string{"-c", `printf '%s' "${DEEPZORA_PDF_POLICY_TOKEN:-none}"`}, nil)
	if err != nil || strings.TrimSpace(legacy) != "inherit" {
		t.Fatalf("legacy PDF extractor env = %q, %v; want inherit", legacy, err)
	}
}
