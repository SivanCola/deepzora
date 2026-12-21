package cli

import (
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// validatedExternalHTTPURL accepts only credential-free http(s) URLs that are
// safe to hand to the operating system's URL launcher.
func validatedExternalHTTPURL(rawURL, subject string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("%s must use a credential-free http(s) URL", subject)
	}
	return u.String(), nil
}

// startMCPOpenTarget launches the platform opener and reaps the helper in the
// background so an interactive session never accumulates zombie processes.
func startMCPOpenTarget(target string) error {
	cmd, err := mcpOpenCommand(target)
	if err != nil {
		return err
	}
	return startMCPOpenCommand(cmd)
}

func startMCPOpenCommand(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
