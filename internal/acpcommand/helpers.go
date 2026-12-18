package acpcommand

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/extension/providerext"
	"github.com/SivanCola/deepzora/internal/history"
	"github.com/SivanCola/deepzora/internal/i18n"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/spf13/pflag"
)

type commandFlagSet interface {
	Output() io.Writer
	Parse([]string) error
	SetOutput(io.Writer)
}

type commandFlagError struct {
	err         error
	output      io.Writer
	parseOutput string
}

func (e *commandFlagError) Error() string { return e.err.Error() }
func (e *commandFlagError) Unwrap() error { return e.err }

func parseCommandFlags(fs commandFlagSet, args []string) (exitCode int, proceed bool) {
	output := fs.Output()
	var parseOutput bytes.Buffer
	fs.SetOutput(&parseOutput)
	err := fs.Parse(args)
	fs.SetOutput(output)
	if err == nil {
		return 0, true
	}
	var parseErr *commandFlagError
	if errors.As(err, &parseErr) {
		if errors.Is(parseErr, flag.ErrHelp) || errors.Is(parseErr, pflag.ErrHelp) {
			_, _ = io.WriteString(os.Stdout, parseErr.parseOutput)
			return 0, false
		}
		fmt.Fprintln(parseErr.output, i18n.M.ErrorPrefix, parseErr.err)
		return 2, false
	}
	if errors.Is(err, flag.ErrHelp) || errors.Is(err, pflag.ErrHelp) {
		_, _ = io.WriteString(os.Stdout, parseOutput.String())
		return 0, false
	}
	fmt.Fprintln(output, i18n.M.ErrorPrefix, err)
	return 2, false
}

func cliHistorySources() []history.Source {
	return []history.Source{{Query: cliSessionService(config.SessionDir()).Query(), Scope: "global"}}
}

var cliSessionServices = struct {
	sync.Mutex
	byRoot map[string]*session.Service
}{byRoot: map[string]*session.Service{}}

func cliSessionService(sessionDir string) *session.Service {
	root := session.RootForSessionDir(sessionDir)
	if root == "" {
		return nil
	}
	cliSessionServices.Lock()
	defer cliSessionServices.Unlock()
	if service := cliSessionServices.byRoot[root]; service != nil {
		return service
	}
	service, err := session.NewService("local", session.NewFilesystemPersistence(root))
	if err != nil {
		return nil
	}
	cliSessionServices.byRoot[root] = service
	return service
}

func resolveModelForCLI(explicitRef string, cfg *config.Config) (ref string, fallback bool, err error) {
	explicitRef = strings.TrimSpace(explicitRef)
	if explicitRef != "" {
		if providerext.PluginRefOwner(explicitRef) != "" {
			return explicitRef, false, nil
		}
		entry, ok := cfg.ResolveModel(explicitRef)
		if !ok {
			return "", false, fmt.Errorf("unknown model %q", explicitRef)
		}
		if !entry.Configured() {
			return "", false, fmt.Errorf("model %q has no API key: add %s=<key> to %s or run `deepzora setup` (shell environment variables are not read)", explicitRef, entry.APIKeyEnv, config.UserCredentialsPath())
		}
		return entry.Name + "/" + entry.Model, false, nil
	}
	ref, fallback, _ = cfg.ResolveNewSessionChatModel()
	return ref, fallback, nil
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
