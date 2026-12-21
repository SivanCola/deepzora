package control

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

const pdfPolicyHelperFlag = "GO_WANT_DEEPZORA_PDF_POLICY_HELPER"

func TestPDFPolicyHelperProcess(t *testing.T) {
	if os.Getenv(pdfPolicyHelperFlag) != "1" {
		return
	}
	token := os.Getenv("DEEPZORA_PDF_POLICY_TOKEN")
	if token == "" {
		token = "none"
	}
	_, _ = fmt.Fprint(os.Stdout, token)
	os.Exit(0)
}

func pdfHelperEnv() []string {
	env := []string{"PATH=/usr/bin:/bin", pdfPolicyHelperFlag + "=1"}
	if root := os.Getenv("SYSTEMROOT"); root != "" {
		env = append(env, "SYSTEMROOT="+root)
	}
	return env
}

func TestPDFTextCommandUsesInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_PDF_POLICY_TOKEN", "inherit")
	t.Setenv(pdfPolicyHelperFlag, "1")
	args := []string{"-test.run=^TestPDFPolicyHelperProcess$"}
	out, _, err := runPDFTextCommandEnv(os.Args[0], args, pdfHelperEnv)
	if err != nil {
		t.Fatalf("runPDFTextCommandEnv: %v", err)
	}
	if strings.TrimSpace(out) != "none" {
		t.Fatalf("PDF extractor inherited token: %q", out)
	}
	legacy, _, err := runPDFTextCommandEnv(os.Args[0], args, nil)
	if err != nil || strings.TrimSpace(legacy) != "inherit" {
		t.Fatalf("legacy PDF extractor env = %q, %v; want inherit", legacy, err)
	}
}
