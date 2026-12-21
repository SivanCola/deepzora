package plugin

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/internal/secrets"
)

// defaultStartupTimeout bounds the real initialize + tools/list handshake.
// The model-facing wait stays shorter so a slow but healthy server can finish
// in the background without holding an interactive turn open.
const defaultStartupTimeout = 30 * time.Second

// DefaultStartupWaitBudget is the maximum time one interactive tool call waits
// for a shared background handshake before asking the model to retry later.
func DefaultStartupWaitBudget() time.Duration { return defaultStartTimeout }

func (s Spec) startupTimeout() time.Duration {
	if s.StartupTimeout > 0 {
		return s.StartupTimeout
	}
	if s.DefaultStartupTimeout > 0 {
		return s.DefaultStartupTimeout
	}
	return defaultStartupTimeout
}

// ResolvedStartupTimeout returns the server override, global default, or the
// built-in background handshake cap, in that order.
func (s Spec) ResolvedStartupTimeout() time.Duration { return s.startupTimeout() }

type startupFailure struct {
	Stage   string
	Elapsed time.Duration
	Stderr  string
	Err     error
	// Policy scopes error and stderr masking to the engine instance that
	// started this server. Nil keeps the process-wide compatibility masker.
	Policy *secrets.Policy
}

func (e *startupFailure) Error() string {
	if e == nil {
		return "MCP startup failed"
	}
	stage := strings.TrimSpace(e.Stage)
	if stage == "" {
		stage = "unknown"
	}
	msg := fmt.Sprintf("MCP startup %s failed after %s: %s", stage, formatElapsed(e.Elapsed), secrets.RedactErrorFor(e.Policy, e.Err))
	if stderr := strings.TrimSpace(e.Stderr); stderr != "" {
		msg += "; stderr: " + stderr
	}
	return msg
}

func (e *startupFailure) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func newStartupFailure(stage string, started time.Time, stderr string, policy *secrets.Policy, err error) error {
	if err == nil {
		return nil
	}
	var existing *startupFailure
	if errors.As(err, &existing) {
		return err
	}
	elapsed := max(time.Since(started), 0)
	redactedStderr := secrets.RedactCredentials(strings.TrimSpace(stderr))
	return &startupFailure{
		Stage:   strings.TrimSpace(stage),
		Elapsed: elapsed,
		Stderr:  secrets.MaskerFor(policy).String(redactedStderr),
		Err:     err,
		Policy:  policy,
	}
}

func startupFailureDetails(err error) (stage string, elapsed time.Duration, stderr string) {
	var startupErr *startupFailure
	if !errors.As(err, &startupErr) || startupErr == nil {
		return "", 0, ""
	}
	return startupErr.Stage, startupErr.Elapsed, startupErr.Stderr
}

func formatElapsed(elapsed time.Duration) string {
	if elapsed < time.Millisecond {
		return elapsed.String()
	}
	return elapsed.Round(time.Millisecond).String()
}

type startupDiagnosticTransport interface {
	startupStderr() string
}

func (c *Client) startupStderr() string {
	if c == nil || c.t == nil {
		return ""
	}
	if diagnostic, ok := c.t.(startupDiagnosticTransport); ok {
		return diagnostic.startupStderr()
	}
	return ""
}
