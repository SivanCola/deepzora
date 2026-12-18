// Package browserhost connects the optional browser module to boot assembly.
//
// Hosts that include the browser module pass Provider(host) through
// boot.Options.BrowserTools. The engine package itself never imports the
// browser implementation, so embedders that do not opt in carry no browser
// code or processes.
package browserhost

import (
	"time"

	"github.com/SivanCola/deepzora/internal/browser"
	"github.com/SivanCola/deepzora/internal/browser/cdp"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/tool"
)

// browserLaunchTimeout bounds the first attach: a browser that has not shown a
// DevTools endpoint by then is reported to the model instead of hanging a turn.
const browserLaunchTimeout = 45 * time.Second

// Provider returns a boot browser-tools provider bound to the host executor.
// A non-nil host executor is used as-is (the host owns its lifecycle); a nil
// host uses the configured CDP backend lazily.
func Provider(host browser.Executor) func(config.BrowserConfig, []string) ([]tool.Tool, func()) {
	return func(cfg config.BrowserConfig, uploadRoots []string) ([]tool.Tool, func()) {
		exec, shutdown := Backend(host, cfg, uploadRoots)
		if exec == nil {
			return nil, nil
		}
		tools := append([]tool.Tool{}, browser.Tools(exec)...)
		tools = append(tools, browser.CapabilityTools(exec)...)
		return tools, shutdown
	}
}

// Backend decides which browser a session drives, and returns the shutdown the
// controller owes it. A host that already brought one — the desktop shell's
// WebContentsViews or Serve's SSH broker — keeps it and stays responsible for
// its lifetime. Otherwise a configured CDP backend gives CLI, Serve, and
// headless sessions the same browser_* tools; nothing is launched until the
// first browser tool call.
// uploadRoots are the session's write roots: a page is untrusted, so a file
// input may only receive files this task already owns.
func Backend(host browser.Executor, cfg config.BrowserConfig, uploadRoots []string) (browser.Executor, func()) {
	if host != nil {
		return host, nil
	}
	if !cfg.Enabled {
		return nil, nil
	}
	lazy := cdp.NewLazy(cdp.Options{
		Endpoint:            cfg.Endpoint,
		AllowRemoteEndpoint: cfg.AllowRemoteEndpoint,
		ChromePath:          cfg.ChromePath,
		ChromeArgs:          cfg.ChromeArgs,
		UserDataDir:         cfg.UserDataDir,
		Headless:            cfg.Headless,
		LaunchTimeout:       browserLaunchTimeout,
		UploadRoots:         uploadRoots,
	})
	return lazy, lazy.Shutdown
}
