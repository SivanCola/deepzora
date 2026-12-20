package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestAuthenticateMCPServerUsesPrivateStateAndReconnects(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	srv := desktopMCPHTTPServer(t)
	defer srv.Close()
	entry := config.PluginEntry{Name: "oauth", Type: "http", URL: srv.URL, Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(dir, entry, true); err != nil {
		t.Fatal(err)
	}

	previousAuthorize, previousOpen := desktopAuthorizeHTTPMCP, desktopOpenMCPAuthorizationURL
	opened := ""
	desktopAuthorizeHTTPMCP = func(_ context.Context, spec plugin.Spec, openURL func(string) error) error {
		if spec.Name != "oauth" || spec.StateDir == "" || strings.HasPrefix(filepath.Clean(spec.StateDir), filepath.Clean(dir)+string(filepath.Separator)) {
			t.Fatalf("OAuth spec must use private Deepzora state: %+v", spec)
		}
		if spec.OAuthHTTPClient == nil {
			t.Fatal("desktop OAuth did not receive the configured proxy-aware HTTP client")
		}
		return openURL("https://auth.example.test/authorize")
	}
	desktopOpenMCPAuthorizationURL = func(_ *App, rawURL string) error { opened = rawURL; return nil }
	t.Cleanup(func() {
		desktopAuthorizeHTTPMCP, desktopOpenMCPAuthorizationURL = previousAuthorize, previousOpen
	})

	app := NewApp()
	app.setTestCtrl(control.New(control.Options{Host: plugin.NewHost()}), "")
	defer app.activeCtrl().Close()
	if err := app.AuthenticateMCPServer("oauth"); err != nil {
		t.Fatalf("AuthenticateMCPServer: %v", err)
	}
	if opened != "https://auth.example.test/authorize" {
		t.Fatalf("opened URL = %q", opened)
	}
	for _, server := range app.MCPServers() {
		if server.Name == "oauth" {
			if server.Status != "connected" {
				t.Fatalf("server after authorization = %+v", server)
			}
			return
		}
	}
	t.Fatal("authorized server missing from desktop view")
}

func TestAuthenticateMCPServerRejectsIneligibleConfigurations(t *testing.T) {
	tests := []struct {
		name  string
		entry config.PluginEntry
	}{
		{name: "stdio", entry: config.PluginEntry{Name: "server", Type: "stdio", Command: "server-mcp"}},
		{name: "static authentication", entry: config.PluginEntry{
			Name: "server", Type: "http", URL: "https://mcp.example.test/mcp",
			Headers: map[string]string{"Authorization": "Bearer configured"},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateDesktopUserDirs(t)
			dir := robustTempDir(t)
			t.Chdir(dir)
			tc.entry.Source = config.MCPSourceUserConfig
			if _, err := config.InstallUserPluginForRoot(dir, tc.entry, true); err != nil {
				t.Fatal(err)
			}

			called := false
			previous := desktopAuthorizeHTTPMCP
			desktopAuthorizeHTTPMCP = func(context.Context, plugin.Spec, func(string) error) error {
				called = true
				return nil
			}
			t.Cleanup(func() { desktopAuthorizeHTTPMCP = previous })

			app := NewApp()
			app.setTestCtrl(control.New(control.Options{Host: plugin.NewHost()}), "")
			defer app.activeCtrl().Close()
			if err := app.AuthenticateMCPServer("server"); err == nil || !strings.Contains(err.Error(), "Streamable HTTP") {
				t.Fatalf("AuthenticateMCPServer error = %v", err)
			}
			if called {
				t.Fatal("ineligible server reached the OAuth implementation")
			}
		})
	}
}

type desktopOAuthFixture struct {
	server *httptest.Server
	mu     sync.Mutex

	codeChallenge      string
	registeredRedirect string
	tokenRequests      int
}

func newDesktopOAuthFixture(t *testing.T) *desktopOAuthFixture {
	t.Helper()
	fixture := &desktopOAuthFixture{}
	var server *httptest.Server
	writeJSON := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			writeJSON(w, map[string]any{
				"resource":              server.URL + "/mcp",
				"authorization_servers": []string{server.URL},
				"scopes_supported":      []string{"mcp:connect"},
			})
		case "/.well-known/oauth-authorization-server":
			writeJSON(w, map[string]any{
				"issuer":                                server.URL,
				"authorization_endpoint":                server.URL + "/authorize",
				"token_endpoint":                        server.URL + "/token",
				"registration_endpoint":                 server.URL + "/register",
				"code_challenge_methods_supported":      []string{"S256"},
				"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
			})
		case "/register":
			var registration map[string]any
			if err := json.NewDecoder(r.Body).Decode(&registration); err != nil {
				http.Error(w, "bad registration", http.StatusBadRequest)
				return
			}
			redirects, _ := registration["redirect_uris"].([]any)
			if len(redirects) == 1 {
				redirect, _ := redirects[0].(string)
				fixture.mu.Lock()
				fixture.registeredRedirect = redirect
				fixture.mu.Unlock()
			}
			writeJSON(w, map[string]any{
				"client_id":                  "deepzora-test",
				"client_secret":              "client-secret",
				"token_endpoint_auth_method": "client_secret_basic",
			})
		case "/token":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "deepzora-test" || pass != "client-secret" {
				http.Error(w, "invalid client", http.StatusUnauthorized)
				return
			}
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad token form", http.StatusBadRequest)
				return
			}
			verifier := r.Form.Get("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			fixture.mu.Lock()
			challenge := fixture.codeChallenge
			fixture.mu.Unlock()
			if verifier == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
			if got := r.Form.Get("resource"); got != server.URL+"/mcp" {
				http.Error(w, "resource mismatch", http.StatusBadRequest)
				return
			}
			fixture.mu.Lock()
			fixture.tokenRequests++
			fixture.mu.Unlock()
			writeJSON(w, map[string]any{
				"access_token":  "access-one",
				"refresh_token": "refresh-one",
				"token_type":    "Bearer",
				"expires_in":    3600,
				"scope":         "mcp:connect",
			})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer access-one" {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf("Bearer resource_metadata=%q, scope=\"mcp:connect\"", server.URL+"/.well-known/oauth-protected-resource"))
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			var request struct {
				ID     *int   `json:"id"`
				Method string `json:"method"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "bad MCP request", http.StatusBadRequest)
				return
			}
			if request.ID == nil {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			var result any
			switch request.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": "2026-07-28",
					"serverInfo":      map[string]any{"name": "oauth-fixture", "version": "1"},
					"capabilities":    map[string]any{"tools": map[string]any{}},
				}
			case "tools/list":
				result = map[string]any{"tools": []map[string]any{{
					"name":        "greet",
					"description": "Greet someone.",
					"inputSchema": map[string]any{"type": "object"},
				}}}
			default:
				result = map[string]any{}
			}
			writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": result})
		default:
			http.NotFound(w, r)
		}
	}))
	fixture.server = server
	t.Cleanup(server.Close)
	return fixture
}

func (f *desktopOAuthFixture) URL() string { return f.server.URL }

func (f *desktopOAuthFixture) completeAuthorization(raw string) error {
	authURL, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if authURL.Path != "/authorize" {
		return fmt.Errorf("authorization path = %q", authURL.Path)
	}
	query := authURL.Query()
	if query.Get("code_challenge_method") != "S256" {
		return fmt.Errorf("code challenge method = %q", query.Get("code_challenge_method"))
	}
	if query.Get("resource") != f.URL()+"/mcp" {
		return fmt.Errorf("authorization resource = %q", query.Get("resource"))
	}
	callback, err := url.Parse(query.Get("redirect_uri"))
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.codeChallenge = query.Get("code_challenge")
	f.mu.Unlock()
	values := callback.Query()
	values.Set("code", "authorization-code")
	values.Set("state", query.Get("state"))
	callback.RawQuery = values.Encode()
	go func() {
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get(callback.String())
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	return nil
}

func (f *desktopOAuthFixture) tokenCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokenRequests
}

func (f *desktopOAuthFixture) redirect() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registeredRedirect
}

func TestAuthenticateMCPServerWebModeUsesBrowserOpenerAndReconnects(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	fixture := newDesktopOAuthFixture(t)
	entry := config.PluginEntry{Name: "oauth", Type: "http", URL: fixture.URL() + "/mcp", Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(dir, entry, true); err != nil {
		t.Fatal(err)
	}

	opened := ""
	app := NewApp()
	app.ctx = t.Context()
	app.localWeb = true
	app.externalURLOpener = func(raw string) error {
		opened = raw
		return fixture.completeAuthorization(raw)
	}
	app.setTestCtrl(control.New(control.Options{
		Host:          plugin.NewHost(),
		WorkspaceRoot: dir,
		MCPConfigureSpec: func(spec *plugin.Spec) {
			spec.StateDir = plugin.MCPStateDir(config.DeepzoraHomeDir(), dir, spec.Name)
		},
	}), "")
	app.tabs["test"].WorkspaceRoot = dir
	defer app.activeCtrl().Close()
	if err := app.AuthenticateMCPServer("oauth"); err != nil {
		t.Fatalf("AuthenticateMCPServer: %v", err)
	}
	if opened == "" || !strings.HasPrefix(opened, fixture.URL()+"/authorize?") {
		t.Fatalf("browser opener received %q, want %s/authorize", opened, fixture.URL())
	}
	if fixture.tokenCount() != 1 {
		t.Fatalf("token requests = %d, want 1", fixture.tokenCount())
	}
	if redirect := fixture.redirect(); !strings.HasPrefix(redirect, "http://127.0.0.1:") {
		t.Fatalf("registered redirect = %q", redirect)
	}
	server, ok := findMCPServerView(app.activeCtrl(), "oauth")
	if !ok || server.Status != "connected" {
		t.Fatalf("server after web authorization = (%+v, %v), want connected", server, ok)
	}
	statePath := filepath.Join(plugin.MCPStateDir(config.DeepzoraHomeDir(), dir, "oauth"), "oauth.json")
	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("OAuth state was not persisted in private state: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("OAuth state mode = %o, want 600", info.Mode().Perm())
	}
}

func TestAuthenticateMCPServerWebModeOpenerFailureFailsFast(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	fixture := newDesktopOAuthFixture(t)
	entry := config.PluginEntry{Name: "oauth", Type: "http", URL: fixture.URL() + "/mcp", Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(dir, entry, true); err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	app.ctx = t.Context()
	app.localWeb = true
	app.externalURLOpener = func(string) error { return errors.New("browser unavailable") }
	app.setTestCtrl(control.New(control.Options{Host: plugin.NewHost()}), "")
	defer app.activeCtrl().Close()
	started := time.Now()
	err := app.AuthenticateMCPServer("oauth")
	if err == nil || !strings.Contains(err.Error(), "browser unavailable") {
		t.Fatalf("AuthenticateMCPServer error = %v, want browser opener failure", err)
	}
	if elapsed := time.Since(started); elapsed > 15*time.Second {
		t.Fatalf("failed browser open waited %s instead of returning promptly", elapsed)
	}
	statePath := filepath.Join(plugin.MCPStateDir(config.DeepzoraHomeDir(), dir, "oauth"), "oauth.json")
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatalf("OAuth state after failed browser open: %v", statErr)
	}
	server, ok := findMCPServerView(app.activeCtrl(), "oauth")
	if ok && server.Status == "connected" {
		t.Fatalf("server connected after failed browser open: %+v", server)
	}
}

func TestAuthenticateMCPServerReconnectStaysOnStartingWorkspace(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	other := robustTempDir(t)
	t.Chdir(dir)
	fixture := newDesktopOAuthFixture(t)
	entry := config.PluginEntry{Name: "oauth", Type: "http", URL: fixture.URL() + "/mcp", Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(dir, entry, true); err != nil {
		t.Fatal(err)
	}

	configureA := func(spec *plugin.Spec) {
		spec.StateDir = plugin.MCPStateDir(config.DeepzoraHomeDir(), dir, spec.Name)
	}
	configureB := func(spec *plugin.Spec) {
		spec.StateDir = plugin.MCPStateDir(config.DeepzoraHomeDir(), other, spec.Name)
	}
	ctrlA := control.New(control.Options{Host: plugin.NewHost(), MCPConfigureSpec: configureA})
	ctrlB := control.New(control.Options{Host: plugin.NewHost(), MCPConfigureSpec: configureB})
	defer ctrlA.Close()
	defer ctrlB.Close()
	app := NewApp()
	app.ctx = t.Context()
	app.localWeb = true
	app.externalURLOpener = func(raw string) error {
		app.mu.Lock()
		app.activeTabID = "second"
		app.mu.Unlock()
		return fixture.completeAuthorization(raw)
	}
	tabA := &WorkspaceTab{ID: "first", Scope: "global", Ready: true, Ctrl: ctrlA, WorkspaceRoot: dir, disabledMCP: map[string]ServerView{}}
	tabB := &WorkspaceTab{ID: "second", Scope: "global", Ready: true, Ctrl: ctrlB, WorkspaceRoot: other, disabledMCP: map[string]ServerView{}}
	app.tabs = map[string]*WorkspaceTab{"first": tabA, "second": tabB}
	app.tabOrder = []string{"first", "second"}
	app.activeTabID = "first"
	if err := app.AuthenticateMCPServer("oauth"); err != nil {
		t.Fatalf("AuthenticateMCPServer: %v", err)
	}
	app.mu.RLock()
	active := app.activeTabID
	app.mu.RUnlock()
	if active != "second" {
		t.Fatalf("active tab = %q, want switched second tab", active)
	}
	server, ok := findMCPServerView(ctrlA, "oauth")
	if !ok || server.Status != "connected" {
		t.Fatalf("starting workspace server = (%+v, %v), want connected", server, ok)
	}
	if leaked, ok := findMCPServerView(ctrlB, "oauth"); ok {
		t.Fatalf("reconnect leaked into newly active workspace: %+v", leaked)
	}
}

func TestAuthenticateMCPServerRejectsExcludedServerBeforeBrowser(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	entry := config.PluginEntry{Name: "excluded", Type: "http", URL: "https://mcp.example.test/mcp", Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(dir, entry, true); err != nil {
		t.Fatal(err)
	}
	host := plugin.NewHost()
	runtime := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, nil, nil)
	runtime.SetServerAdmission(func(string) bool { return false })
	previous := desktopAuthorizeHTTPMCP
	authorized := false
	desktopAuthorizeHTTPMCP = func(context.Context, plugin.Spec, func(string) error) error {
		authorized = true
		return nil
	}
	t.Cleanup(func() { desktopAuthorizeHTTPMCP = previous })
	app := NewApp()
	app.setTestCtrl(control.New(control.Options{Host: host, CapabilityRuntime: runtime}), "")
	defer app.activeCtrl().Close()
	err := app.AuthenticateMCPServer("excluded")
	if err == nil || !strings.Contains(err.Error(), "excluded by the active session preset") {
		t.Fatalf("AuthenticateMCPServer error = %v, want admission refusal", err)
	}
	if authorized {
		t.Fatal("excluded MCP server reached OAuth discovery/browser flow")
	}
}

func TestMCPAuthorizationURLOpenerValidationAndRouting(t *testing.T) {
	if err := desktopOpenMCPAuthorizationURL(nil, "https://example.test/authorize"); err == nil {
		t.Fatal("nil app opened an authorization URL")
	}
	app := NewApp()
	app.ctx = context.Background()
	app.localWeb = true
	if err := desktopOpenMCPAuthorizationURL(app, "https://example.test/authorize"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("missing Web opener error = %v, want fail-closed error", err)
	}
	opened := 0
	app.externalURLOpener = func(string) error {
		opened++
		return nil
	}
	for _, raw := range []string{"", "javascript:alert(1)", "file:///etc/passwd", "https://user:pass@example.test/authorize", "http:///missing-host"} {
		if err := desktopOpenMCPAuthorizationURL(app, raw); err == nil {
			t.Errorf("authorization URL %q was accepted", raw)
		}
	}
	if opened != 0 {
		t.Fatalf("unsafe URLs reached the browser opener %d times", opened)
	}
	app.externalURLOpener = func(string) error { return errors.New("no browser available") }
	if err := desktopOpenMCPAuthorizationURL(app, "https://example.test/authorize"); err == nil || !strings.Contains(err.Error(), "no browser available") {
		t.Fatalf("browser opener error = %v", err)
	}

	app.localWeb = false
	host := &recordingNativeHost{}
	app.setNativeHost(host)
	app.externalURLOpener = func(string) error {
		t.Fatal("desktop mode called the Web browser opener")
		return nil
	}
	if err := desktopOpenMCPAuthorizationURL(app, "https://example.test/authorize?x=1"); err != nil {
		t.Fatalf("desktop authorization URL: %v", err)
	}
	assertHostCalls(t, host, "OpenExternal:https://example.test/authorize?x=1")
}

func TestOpenWebBrowserReturnsMissingLauncherError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows opens URLs through the system rundll32 handler")
	}
	t.Setenv("PATH", t.TempDir())
	if err := openWebBrowser("https://example.test/authorize"); err == nil {
		t.Fatal("openWebBrowser succeeded without a browser launcher")
	}
}
