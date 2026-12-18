package boot

import (
	"bytes"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/sandbox"
	"github.com/SivanCola/deepzora/internal/tool"
	"github.com/SivanCola/deepzora/internal/tool/builtin"
)

func TestAddBuiltinsExplicitEmptyRegistersNoBuiltins(t *testing.T) {
	for _, workDir := range []string{t.TempDir(), ""} {
		reg := tool.NewRegistry()
		var stderr bytes.Buffer
		addBuiltins(reg, nil, true, []string{t.TempDir()}, nil, sandbox.Spec{}, time.Second,
			builtin.SearchSpec{}, &stderr, workDir, netclient.ProxySpec{}, nil, nil,
			builtin.SessionDataGuard{}, builtin.ManagedConfigPaths{}, nil, nil, nil, nil, nil, nil, nil)
		if names := reg.Names(); len(names) != 0 {
			t.Fatalf("explicit empty selection registered builtins with workDir=%q: %v", workDir, names)
		}
	}
}
