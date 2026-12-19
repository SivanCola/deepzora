//go:build windows

package hook

import (
	"context"
	"os/exec"

	"github.com/SivanCola/deepzora/internal/proc"
	"github.com/SivanCola/deepzora/internal/sandbox"
)

func windowsBatchCommand(ctx context.Context, command string) (*exec.Cmd, bool) {
	return windowsBatchCommandWithEnv(ctx, command, nil)
}

func windowsBatchCommandWithEnv(ctx context.Context, command string, processEnv func() []string) (*exec.Cmd, bool) {
	commandLine, ok := windowsBatchCommandLine(command)
	return newWindowsBatchCommandWithEnv(ctx, commandLine, ok, processEnv)
}

func windowsBatchArgvCommand(ctx context.Context, command string, args []string) (*exec.Cmd, bool) {
	return windowsBatchArgvCommandWithEnv(ctx, command, args, nil)
}

func windowsBatchArgvCommandWithEnv(ctx context.Context, command string, args []string, processEnv func() []string) (*exec.Cmd, bool) {
	commandLine, ok := windowsBatchArgvCommandLine(command, args)
	return newWindowsBatchCommandWithEnv(ctx, commandLine, ok, processEnv)
}

func windowsCmdShellCommand(ctx context.Context, command string) (*exec.Cmd, bool) {
	return windowsCmdShellCommandWithEnv(ctx, command, nil)
}

func windowsCmdShellCommandWithEnv(ctx context.Context, command string, processEnv func() []string) (*exec.Cmd, bool) {
	return newWindowsBatchCommandWithEnv(ctx, windowsCmdCommandLine(command), true, processEnv)
}

func newWindowsBatchCommand(ctx context.Context, commandLine string, ok bool) (*exec.Cmd, bool) {
	return newWindowsBatchCommandWithEnv(ctx, commandLine, ok, nil)
}

func newWindowsBatchCommandWithEnv(ctx context.Context, commandLine string, ok bool, processEnv func() []string) (*exec.Cmd, bool) {
	if !ok {
		return nil, false
	}
	exe := "cmd.exe"
	if processEnv != nil {
		resolved, err := sandbox.LookPathWithEnv("cmd.exe", processEnv)
		if err != nil {
			return nil, false
		}
		exe = resolved
	}
	cmd := proc.CommandContext(ctx, exe)
	// cmd.exe does not use CommandLineToArgvW. Supply the exact command line so
	// Go does not backslash-escape the leading quoted batch path.
	cmd.Args = nil
	cmd.SysProcAttr.CmdLine = commandLine
	return cmd, true
}
