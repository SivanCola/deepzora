package boot

import (
	"fmt"
	"io"
	"os"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/hook"
	"github.com/SivanCola/deepzora/internal/lsp"
	"github.com/SivanCola/deepzora/internal/sandbox"
)

func newBootHookRunner(resolved []hook.ResolvedHook, root string, shell sandbox.Shell, sink event.Sink, home ...string) *hook.Runner {
	instanceHome := ""
	if len(home) > 0 {
		instanceHome = home[0]
	}
	if held, pending := hook.PendingProjectHooks(hook.LoadOptions{ProjectRoot: root, DeepzoraHomeDir: instanceHome}); pending {
		sink.Emit(projectHooksHeldEvent(held))
	}
	return newHookRunner(resolved, root, shell,
		func(msg string) { sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: msg}) })
}

// NewCommandHookRunner resolves hooks for a command that drives an agent
// without Build, from the sources load names; hooks run in load.ProjectRoot.
// Resolving shellCfg may execute its path, so it must come from a source the
// command trusts as much as the hooks themselves. Warnings go to warn.
func NewCommandHookRunner(shellCfg config.ShellConfig, load hook.LoadOptions, warn io.Writer) *hook.Runner {
	shell := sandbox.ResolveShell(shellCfg.Prefer, shellCfg.Path, warn)
	return newHookRunner(hook.Load(load), load.ProjectRoot, shell,
		func(msg string) { _, _ = fmt.Fprintln(warn, msg) })
}

func newHookRunner(resolved []hook.ResolvedHook, root string, shell sandbox.Shell, notify func(string)) *hook.Runner {
	runtime := hook.RuntimeOptions{}
	if shell.Kind == sandbox.ShellBash {
		runtime.BashPath = shell.Path
	}
	return hook.NewRunner(resolved, root, hook.NewDefaultSpawner(runtime), notify)
}

func projectWriteAccessPersister(root, home string) control.PersistWriteAccessFunc {
	return func(dirs []string, permRule string) error {
		if home == "" {
			home = config.DeepzoraHomeDir()
		}
		return config.PersistWorkspaceWriteAccess(home, root, dirs, permRule)
	}
}

func userHomeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

// projectHooksHeldEvent says which project hooks did not load and how to let them.
func projectHooksHeldEvent(p config.ProjectProgram) event.Event {
	return event.Event{
		Kind:   event.Notice,
		Level:  event.LevelWarn,
		Text:   "This project's hooks are off until you approve them.",
		Detail: fmt.Sprintf("%s declares: %s\nRun `deepzora trust` in this workspace to review and approve them; any later change needs approval again.", p.Name, p.Detail),
	}
}

// verifiedLSPSpecs checks a workspace-declared server against its approval
// before every start, so a file it names that changed mid-session is refused.
func verifiedLSPSpecs(cfg *config.Config) map[string]lsp.ServerSpec {
	specs := LSPSpecs(cfg.LSP)
	for lang, spec := range specs {
		spec.Verify = cfg.ProjectProgramVerifier(config.ProjectProgramLSP, lang)
		specs[lang] = spec
	}
	return specs
}
