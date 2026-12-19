//go:build !windows

package hook

import (
	"context"
	"os/exec"
)

func windowsBatchCommand(context.Context, string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsBatchCommandWithEnv(context.Context, string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsBatchArgvCommand(context.Context, string, []string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsBatchArgvCommandWithEnv(context.Context, string, []string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsCmdShellCommand(context.Context, string) (*exec.Cmd, bool) {
	return nil, false
}

func windowsCmdShellCommandWithEnv(context.Context, string, func() []string) (*exec.Cmd, bool) {
	return nil, false
}
