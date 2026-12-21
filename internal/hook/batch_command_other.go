//go:build !windows

package hook

import (
	"context"
	"os/exec"
)

func windowsBatchCommandWithEnv(context.Context, string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsBatchArgvCommandWithEnv(context.Context, string, []string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsCmdShellCommandWithEnv(context.Context, string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}
