package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/desktop/internal/botchannels"
	"github.com/SivanCola/deepzora/internal/browser"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

func writeDesktopModuleConfigForTest(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(config.DeepzoraHomeDir(), "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopBrowserModuleGatesHostExecutorsAndPreview(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	app.hostShell = &hostShellBridge{app: app}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<!doctype html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab := &WorkspaceTab{ID: "tab-browser-module", SessionID: "session", Scope: "project", WorkspaceRoot: root}
	tab.sink = &tabEventSink{tabID: tab.ID, app: app}
	app.tabs[tab.ID] = tab
	request := FileBrowserPreviewRequest{Source: "workspace", Path: "index.html", OperationID: "gate-preview"}

	if exec := app.browserExecutorForTab(tab); exec != nil {
		t.Fatalf("browser executor without the browser module = %T, want nil", exec)
	}
	if exec := app.hostBrowserExecutorForTab(tab.ID); exec != nil {
		t.Fatalf("host browser executor without the browser module = %T, want nil", exec)
	}
	if _, err := app.OpenFileBrowserPreviewForTab(tab.ID, request); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("preview without the browser module = %v, want ErrDesktopModuleDisabled", err)
	}
	if _, err := app.CreateWorkspaceBrowserPreviewForTab(tab.ID, "index.html"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("workspace browser preview without the browser module = %v, want ErrDesktopModuleDisabled", err)
	}
	if _, err := app.CreatePresentedBrowserPreviewForTab(tab.ID, "call-1", "index.html"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("presented browser preview without the browser module = %v, want ErrDesktopModuleDisabled", err)
	}
	if len(app.filePreviews.bindings) != 0 {
		t.Fatalf("disabled browser module left %d preview bindings", len(app.filePreviews.bindings))
	}

	enableDesktopBrowserModuleForTest(t)
	if exec := app.browserExecutorForTab(tab); exec == nil {
		t.Fatal("installed browser module did not expose the tab browser executor")
	}
	if exec := app.hostBrowserExecutorForTab(tab.ID); exec == nil {
		t.Fatal("installed browser module did not expose the host browser executor")
	}

	writeDesktopModuleConfigForTest(t, "[modules]\nbrowser = false\n")
	if exec := app.browserExecutorForTab(tab); exec != nil {
		t.Fatalf("narrowed browser module still exposed executor %T", exec)
	}
	if exec := app.hostBrowserExecutorForTab(tab.ID); exec != nil {
		t.Fatalf("narrowed browser module still exposed host executor %T", exec)
	}
	if _, err := app.OpenFileBrowserPreviewForTab(tab.ID, request); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("preview with narrowed browser module = %v, want ErrDesktopModuleDisabled", err)
	}
}

func TestDesktopHostBrowserExecutorFailsClosedWhenModuleDisabled(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	enableDesktopBrowserModuleForTest(t)
	app := NewApp()
	app.hostShell = &hostShellBridge{app: app}
	host := &fakeBrowserHost{}
	exec := &hostBrowserExecutor{app: app, host: host, tabID: "tab-browser-grant", grantID: "grant-browser"}
	if !exec.Available(context.Background()) {
		t.Fatal("installed browser module made the host executor unavailable")
	}
	writeDesktopModuleConfigForTest(t, "[modules]\nbrowser = false\n")
	if exec.Available(context.Background()) {
		t.Fatal("host browser executor survived the browser module being disabled")
	}
	if _, err := exec.Tabs(context.Background()); !errors.Is(err, browser.ErrNoGrant) {
		t.Fatalf("disabled host browser executor call = %v, want browser.ErrNoGrant", err)
	}
	if calls := host.methods(); len(calls) != 0 {
		t.Fatalf("disabled host browser executor reached the shell: %v", calls)
	}
}

func TestDesktopSchedulerModuleGatesHeartbeatAPI(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	app.heartbeat = newHeartbeatEngine(app)
	tasks := []HeartbeatTask{{ID: "task-gate", Title: "Gate", Prompt: "ping", Interval: "1h", Enabled: true}}

	if err := app.HeartbeatSaveTasks(tasks); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("HeartbeatSaveTasks without scheduler module = %v, want ErrDesktopModuleDisabled", err)
	}
	if view, err := app.HeartbeatSaveConfig(HeartbeatConfigUpdate{Tasks: tasks}); !errors.Is(err, ErrDesktopModuleDisabled) || len(view.Tasks) != 0 {
		t.Fatalf("HeartbeatSaveConfig without scheduler module = %+v, %v", view, err)
	}
	if _, err := os.Stat(filepath.Join(config.MemoryUserDir(), "heartbeat-tasks.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disabled scheduler module wrote heartbeat tasks: %v", err)
	}
	if got := app.HeartbeatListTasks(); len(got) != 0 {
		t.Fatalf("HeartbeatListTasks without scheduler module = %+v", got)
	}
	if got := app.HeartbeatReloadTasks(); len(got) != 0 {
		t.Fatalf("HeartbeatReloadTasks without scheduler module = %+v", got)
	}
	if view := app.HeartbeatReloadConfig(); len(view.Tasks) != 0 {
		t.Fatalf("HeartbeatReloadConfig without scheduler module = %+v", view)
	}

	enableDesktopSchedulerModuleForTest(t)
	if err := app.HeartbeatSaveTasks(tasks); err != nil {
		t.Fatalf("HeartbeatSaveTasks with scheduler module: %v", err)
	}
	current := app.HeartbeatReloadConfig()
	if len(current.Tasks) != 1 || current.Tasks[0].ID != "task-gate" {
		t.Fatalf("HeartbeatReloadConfig after save = %+v", current)
	}
	updated := current.Tasks
	updated[0].Title = "Updated"
	saved, err := app.HeartbeatSaveConfig(HeartbeatConfigUpdate{Revision: current.Revision, ETag: current.ETag, Tasks: updated})
	if err != nil || len(saved.Tasks) != 1 || saved.Tasks[0].Title != "Updated" {
		t.Fatalf("HeartbeatSaveConfig with scheduler module = %+v, %v", saved, err)
	}

	writeDesktopModuleConfigForTest(t, "[modules]\nscheduler = false\n")
	if err := app.HeartbeatSaveTasks(tasks); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("narrowed scheduler HeartbeatSaveTasks = %v, want ErrDesktopModuleDisabled", err)
	}
	if got := app.HeartbeatReloadTasks(); len(got) != 0 {
		t.Fatalf("narrowed scheduler exposed heartbeat tasks: %+v", got)
	}
}

func TestHeartbeatTickSkipsWhenSchedulerModuleNarrowed(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	engine := newHeartbeatEngine(app)
	if err := engine.saveTasks([]HeartbeatTask{{ID: "a", Title: "A", Interval: "1h", Enabled: false}}); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	engine.tasks = engine.loadTasks()
	engine.mu.Unlock()
	if err := engine.saveTasks([]HeartbeatTask{
		{ID: "a", Title: "A", Interval: "1h", Enabled: false},
		{ID: "b", Title: "B", Interval: "1h", Enabled: false},
	}); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(engine.configPath(), future, future); err != nil {
		t.Fatal(err)
	}
	// A non-empty task file is legacy usage and would otherwise auto-enable
	// scheduler; the explicit module switch keeps it narrowed off.
	writeDesktopModuleConfigForTest(t, "[modules]\nscheduler = false\n")

	engine.tick()
	if tasks := engine.ListTasks(); len(tasks) != 1 || tasks[0].ID != "a" {
		t.Fatalf("disabled scheduler tick adopted external edit: %+v", tasks)
	}

	enableDesktopSchedulerModuleForTest(t)
	if err := os.Remove(filepath.Join(config.DeepzoraHomeDir(), "config.toml")); err != nil {
		t.Fatal(err)
	}
	engine.tick()
	if tasks := engine.ListTasks(); len(tasks) != 2 || tasks[1].ID != "b" {
		t.Fatalf("scheduler tick did not resume after module installed: %+v", tasks)
	}
}

func TestTeamBackgroundLoopsSkipWhenTeamModuleNarrowed(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	app.ctx = t.Context()
	t.Cleanup(func() {
		if err := app.stopTeamHost(); err != nil {
			t.Error(err)
		}
	})
	agentID := ""
	if _, err := desktopTeamStore().Update(t.Context(), func(r *teamroster.Roster) error {
		member := r.AddAgent(teamroster.Agent{Name: "Ada", Main: true})
		agentID = member.ID
		r.Prefs.MemoryReview = true
		r.Prefs.MemoryReviewStartedAt = time.Now().UTC()
		return r.Validate()
	}); err != nil {
		t.Fatal(err)
	}
	// Non-empty roster data is legacy usage; keep Team narrowed off explicitly.
	writeDesktopModuleConfigForTest(t, "[modules]\nteam = false\n")

	if err := app.tickTeamSchedules(t.Context(), time.Now()); err != nil {
		t.Fatalf("tickTeamSchedules without team module: %v", err)
	}
	if app.teamState.schedulesRecovered {
		t.Fatal("disabled team module recovered/dispatched schedules")
	}
	reviews := &teamMemoryReviews{app: app, ctx: t.Context()}
	if err := reviews.run(team.SeatRef{Agent: agentID}); err != nil {
		t.Fatalf("team memory review without team module: %v", err)
	}
	app.teamState.mu.Lock()
	host := app.teamState.host
	app.teamState.mu.Unlock()
	if host != nil {
		t.Fatal("disabled team module started host from background loops")
	}
}

func TestBotReceiveStopsWhenBotsModuleNarrowed(t *testing.T) {
	app, r := botTestRuntime(t)
	writeDesktopModuleConfigForTest(t, "[modules]\nbots = false\n")
	err := app.receiveBotMessage(t.Context(), r, botchannels.Incoming{ID: "narrowed", ChatID: "allowed-chat", SenderID: "allowed-sender", Text: "/help"})
	if !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("receiveBotMessage with narrowed bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	if len(r.output) != 0 {
		t.Fatalf("narrowed bots module enqueued replies: %d", len(r.output))
	}
	r.mu.Lock()
	status := r.status
	r.mu.Unlock()
	if status != "stopped" {
		t.Fatalf("narrowed bot status = %q, want stopped", status)
	}
}

func TestBotRunningChannelStopsWhenBotsModuleNarrowed(t *testing.T) {
	app, r := botTestRuntime(t)
	ctx, cancel := context.WithCancel(t.Context())
	r.cancel = cancel
	adapter := &blockedBotAdapter{ready: make(chan struct{}), sendStarted: make(chan struct{})}
	go func() { defer close(r.done); app.runBotChannel(ctx, r, adapter) }()
	select {
	case <-adapter.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked bot adapter did not become ready")
	}
	writeDesktopModuleConfigForTest(t, "[modules]\nbots = false\n")
	select {
	case <-r.done:
	case <-time.After(3 * time.Second):
		t.Fatal("narrowed bots module did not stop the running channel")
	}
	r.mu.Lock()
	status := r.status
	r.mu.Unlock()
	if status != "stopped" {
		t.Fatalf("narrowed running bot status = %q, want stopped", status)
	}
}

func TestBrowserTeamAgentForTabRequiresBrowserAndTeamModules(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	app.mu.Lock()
	app.tabs = map[string]*WorkspaceTab{
		"tab-scope": {ID: "tab-scope", teamSeat: disabledTeamSeat{}},
	}
	app.mu.Unlock()
	if got := app.BrowserTeamAgentForTab("tab-scope"); got != "" {
		t.Fatalf("BrowserTeamAgentForTab without modules = %q, want empty", got)
	}
	enableDesktopTeamModuleForTest(t)
	if got := app.BrowserTeamAgentForTab("tab-scope"); got != "" {
		t.Fatalf("BrowserTeamAgentForTab with team only = %q, want empty", got)
	}
	enableDesktopBrowserModuleForTest(t)
	if got := app.BrowserTeamAgentForTab("tab-scope"); got != "agent-1" {
		t.Fatalf("BrowserTeamAgentForTab with browser+team = %q, want agent-1", got)
	}
	writeDesktopModuleConfigForTest(t, "[modules]\nbrowser = false\n")
	if got := app.BrowserTeamAgentForTab("tab-scope"); got != "" {
		t.Fatalf("BrowserTeamAgentForTab with browser narrowed = %q, want empty", got)
	}
}

func TestDesktopBotsModuleGatesChannelAPIs(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	app := NewApp()
	validInput := BotConnectionInput{Config: botchannels.Config{ID: "gate", Name: "Gate", Provider: "telegram", SessionID: "s", ChatID: "c", SenderID: "u"}, Secret: "fixture-secret"}

	expectDisabled := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, ErrDesktopModuleDisabled) {
			t.Fatalf("%s without bots module = %v, want ErrDesktopModuleDisabled", label, err)
		}
	}
	expectDisabled("SaveBotConnection", app.SaveBotConnection(validInput))
	if _, err := app.ListBotChannels(); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("ListBotChannels without bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	expectDisabled("ConnectBotChannel", app.ConnectBotChannel("gate"))
	expectDisabled("DisconnectBotChannel", app.DisconnectBotChannel("gate"))
	expectDisabled("DeleteBotConnection", app.DeleteBotConnection("gate"))
	if _, err := app.BeginWeixinBotLogin(); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("BeginWeixinBotLogin without bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	if _, err := app.PollWeixinBotLogin("missing"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("PollWeixinBotLogin without bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	if _, err := app.BeginFeishuBotLogin("feishu"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("BeginFeishuBotLogin without bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	if _, err := app.PollFeishuBotLogin("missing"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("PollFeishuBotLogin without bots module = %v, want ErrDesktopModuleDisabled", err)
	}
	expectDisabled("TestBotModel", app.TestBotModel("provider/model"))
	expectDisabled("OpenBotMemberHistory", app.OpenBotMemberHistory("gate"))
	if entries, err := app.botStore().Read(); err != nil || len(entries) != 0 {
		t.Fatalf("disabled bots module wrote channel entries: %+v, %v", entries, err)
	}

	// Bots shares Team identity: installing Team alone must not enable channels.
	enableDesktopTeamModuleForTest(t)
	expectDisabled("SaveBotConnection with team only", app.SaveBotConnection(validInput))

	enableDesktopModuleForTest(t, modules.Bots)
	if err := app.SaveBotConnection(validInput); err != nil {
		t.Fatalf("SaveBotConnection with bots module: %v", err)
	}
	view, err := app.ListBotChannels()
	if err != nil || len(view.Connections) != 1 || view.Connections[0].HasSecret != true {
		t.Fatalf("ListBotChannels with bots module = %+v, %v", view, err)
	}
	if err := app.DeleteBotConnection("gate"); err != nil {
		t.Fatalf("DeleteBotConnection with bots module: %v", err)
	}
	writeDesktopModuleConfigForTest(t, "[modules]\nbots = false\n")
	expectDisabled("narrowed SaveBotConnection", app.SaveBotConnection(validInput))
}
