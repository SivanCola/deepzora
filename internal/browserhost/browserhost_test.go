package browserhost

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/browser"
	"github.com/SivanCola/deepzora/internal/config"
)

type fakeExecutor struct{}

func (fakeExecutor) Tabs(context.Context) ([]browser.Tab, error) { return nil, nil }
func (fakeExecutor) Open(context.Context, browser.OpenRequest) (browser.Tab, error) {
	return browser.Tab{}, browser.ErrNoGrant
}
func (fakeExecutor) PreviewFile(context.Context, browser.FilePreviewRequest) (browser.Tab, error) {
	return browser.Tab{}, browser.ErrNoGrant
}
func (fakeExecutor) Navigate(context.Context, browser.NavigateRequest) (browser.Tab, error) {
	return browser.Tab{}, browser.ErrNoGrant
}
func (fakeExecutor) Snapshot(context.Context, browser.SnapshotRequest) (browser.Snapshot, error) {
	return browser.Snapshot{}, browser.ErrNoGrant
}
func (fakeExecutor) Screenshot(context.Context, browser.ScreenshotRequest) (browser.Screenshot, error) {
	return browser.Screenshot{}, browser.ErrNoGrant
}
func (fakeExecutor) Act(context.Context, browser.ActRequest) (browser.ActResult, error) {
	return browser.ActResult{}, browser.ErrNoGrant
}
func (fakeExecutor) Downloads(context.Context, browser.DownloadsRequest) ([]browser.Download, error) {
	return nil, browser.ErrNoGrant
}
func (fakeExecutor) Close(context.Context, browser.CloseRequest) error { return browser.ErrNoGrant }

func TestBackendPrefersTheHostBrowser(t *testing.T) {
	host := fakeExecutor{}
	roots := []string{t.TempDir()}
	exec, shutdown := Backend(host, config.BrowserConfig{Enabled: true}, roots)
	if exec == nil || shutdown != nil {
		t.Fatalf("host browser = %v with shutdown %v, want the host executor and no shutdown", exec, shutdown != nil)
	}
	if exec, shutdown := Backend(nil, config.BrowserConfig{}, roots); exec != nil || shutdown != nil {
		t.Fatalf("disabled backend = %v, want no browser", exec)
	}
	exec, shutdown = Backend(nil, config.BrowserConfig{Enabled: true}, roots)
	if exec == nil || shutdown == nil {
		t.Fatal("an enabled backend must return an executor and the shutdown that reaps it")
	}
	shutdown()
}

func TestProviderRegistersBrowserToolsForHost(t *testing.T) {
	tools, shutdown := Provider(fakeExecutor{})(config.BrowserConfig{}, nil)
	if len(tools) == 0 || shutdown != nil {
		t.Fatalf("provider = %d tools, shutdown %v; want tools and host-owned lifecycle", len(tools), shutdown != nil)
	}
	if tools, shutdown := Provider(nil)(config.BrowserConfig{}, nil); len(tools) != 0 || shutdown != nil {
		t.Fatalf("disabled provider = %d tools, shutdown %v; want none", len(tools), shutdown != nil)
	}
}
