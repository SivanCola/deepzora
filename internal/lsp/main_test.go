package lsp

import (
	"os"
	"testing"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	if os.Getenv("DEEPZORA_LSP_TEST_HELPER") == "1" {
		runFakeLSPHelper()
		return
	}
	goleak.VerifyTestMain(m)
}
