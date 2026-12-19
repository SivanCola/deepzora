package boot

import (
	"fmt"
	"io"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/hook"
	"github.com/SivanCola/deepzora/internal/lsp"
	"github.com/SivanCola/deepzora/internal/sandbox"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func newBootHookRunner(resolved []hook.ResolvedHook, root string, shell sandbox.Shell, sink event.Sink, home string, failClosedGlobalHome bool, writableRoots []string, policy *secrets.Policy) *hook.Runner {
	if held, pending := hook.PendingProjectHooks(hook.LoadOptions{ProjectRoot: root, DeepzoraHomeDir: home, FailClosedGlobalHome: failClosedGlobalHome, WritableRoots: writableRoots}); pending {
		sink.Emit(projectHooksHeldEvent(held))
	}
	return newHookRunner(resolved, root, shell,
		func(msg string) { sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: msg}) }, policy)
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

func newHookRunner(resolved []hook.ResolvedHook, root string, shell sandbox.Shell, notify func(string), policy ...*secrets.Policy) *hook.Runner {
	runtime := hook.RuntimeOptions{}
	if len(policy) > 0 && policy[0] != nil {
		runtime.ProcessEnv = policy[0].ProcessEnv
	}
	if shell.Kind == sandbox.ShellBash {
		runtime.BashPath = shell.Path
	}
	return hook.NewRunner(resolved, root, hook.NewDefaultSpawner(runtime), notify)
}

func projectWriteAccessPersister(root, home, userHome string) control.PersistWriteAccessFunc {
	return func(dirs []string, permRule string) error {
		return config.PersistWorkspaceWriteAccessAt(home, userHome, root, dirs, permRule)
	}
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
