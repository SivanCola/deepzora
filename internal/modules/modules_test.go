package modules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func boolPtr(v bool) *bool { return &v }

func installOfficialModule(t *testing.T, home, name string, enabled bool) {
	t.Helper()
	st, err := pluginpkg.LoadState(home)
	if err != nil {
		t.Fatal(err)
	}
	replaced := false
	for i := range st.Plugins {
		if st.Plugins[i].Name == name && st.Plugins[i].Source == "plugincenter:official/"+name {
			st.Plugins[i].Enabled = enabled
			replaced = true
		}
	}
	if !replaced {
		st.Plugins = append(st.Plugins, pluginpkg.InstalledPlugin{
			Name:    name,
			Source:  "plugincenter:official/" + name,
			Root:    "plugins/" + name,
			Enabled: enabled,
		})
	}
	if err := pluginpkg.SaveState(home, st); err != nil {
		t.Fatal(err)
	}
}

func TestResolveFreshHomeOnlyPreinstallsCoding(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	sel := ResolveAt(home, state, config.Default())
	if !sel.CodingEnabled() || sel.State(Coding).Source != "builtin" {
		t.Fatalf("coding = %+v", sel.State(Coding))
	}
	for _, id := range []ID{Browser, Team, Scheduler, Bots} {
		if sel.Enabled(id) || sel.State(id).Installed {
			t.Fatalf("%s must not be installed on a fresh home: %+v", id, sel.State(id))
		}
	}
}

func TestResolveConfigCanOnlyNarrow(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	cfg := config.Default()
	cfg.Modules.Coding = boolPtr(false)
	cfg.Modules.Team = boolPtr(true)
	sel := ResolveAt(home, state, cfg)
	if sel.CodingEnabled() {
		t.Fatal("config true/false did not disable coding")
	}
	if sel.TeamEnabled() {
		t.Fatal("config enabled an uninstalled optional module")
	}
	installOfficialModule(t, home, "team", false)
	sel = ResolveAt(home, state, cfg)
	if sel.TeamEnabled() {
		t.Fatal("config widened a disabled official module")
	}
}

func TestResolveDisablesModuleWithInvalidRecordedAuthorization(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	installOfficialModule(t, home, "team", true)
	setAuth := func(tier string) {
		st, err := pluginpkg.LoadState(home)
		if err != nil {
			t.Fatal(err)
		}
		for i := range st.Plugins {
			if st.Plugins[i].Name == "team" {
				st.Plugins[i].AuthorizedTier = tier
			}
		}
		if err := pluginpkg.SaveState(home, st); err != nil {
			t.Fatal(err)
		}
	}
	setAuth("bogus")
	if sel := ResolveAt(home, state, nil); sel.TeamEnabled() {
		t.Fatalf("invalid recorded authorization enabled Team: %+v", sel.State(Team))
	}
	setAuth("basic")
	if sel := ResolveAt(home, state, nil); !sel.TeamEnabled() {
		t.Fatalf("basic recorded authorization disabled Team: %+v", sel.State(Team))
	}
}

func TestResolveBotsRequiresSharedTeamIdentity(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	installOfficialModule(t, home, "bots", true)
	sel := ResolveAt(home, state, nil)
	if sel.BotsEnabled() || sel.Enabled(Bots) {
		t.Fatal("bots must require team member identity")
	}
	installOfficialModule(t, home, "team", true)
	sel = ResolveAt(home, state, nil)
	if !sel.BotsEnabled() || !sel.TeamEnabled() {
		t.Fatalf("bots with team = %+v", sel.States())
	}
	sel = sel.WithEnabled(Team, false)
	if sel.BotsEnabled() {
		t.Fatal("narrowing team did not narrow bots")
	}
}

func TestResolveLegacyUpgradeKeepsUsedModules(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "team", "roster.json"), `{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}`)
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	write(filepath.Join(home, "bot-channels", "connections.json"), `[{"id":"bot-1","name":"Bot","provider":"telegram"}]`)
	write(filepath.Join(state, "browser", "operations-v1.json"), `{"version":1,"operations":{"op-1":{"id":"op-1","state":"executed"}}}`)
	cfg := config.Default()
	sel := ResolveAt(home, state, cfg)
	for _, id := range []ID{Browser, Team, Scheduler, Bots} {
		if !sel.Enabled(id) || sel.State(id).Source != "legacy" {
			t.Fatalf("%s legacy state = %+v enabled=%v", id, sel.State(id), sel.Enabled(id))
		}
	}
	cfg.Modules.Scheduler = boolPtr(false)
	sel = ResolveAt(home, state, cfg)
	if sel.SchedulerEnabled() {
		t.Fatal("legacy scheduler ignored config narrowing")
	}
	write(filepath.Join(home, "plugin-center.lock.json"), `{"version":1,"entries":[],"removed":["official/scheduler"]}`)
	cfg.Modules.Scheduler = nil
	if ResolveAt(home, state, cfg).SchedulerEnabled() {
		t.Fatal("uninstalled official scheduler was resurrected from legacy marker")
	}
	if !ResolveAt(home, state, cfg).TeamEnabled() {
		t.Fatal("unrelated legacy team module was dropped")
	}
	cfg.Modules.Scheduler = boolPtr(false)
	fresh := ResolveAt(t.TempDir(), t.TempDir(), cfg)
	if fresh.BrowserEnabled() || fresh.TeamEnabled() || fresh.SchedulerEnabled() || fresh.BotsEnabled() {
		t.Fatalf("empty homes inherited legacy modules: %+v", fresh.States())
	}
}

func TestResolveEmptyLegacyCollectionsDoNotInstallModules(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "team", "roster.json"), `{"schemaVersion":1,"agents":[],"groups":[]}`)
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"schemaVersion":2,"tasks":[]}`)
	write(filepath.Join(state, "browser", "operations-v1.json"), `{"version":1,"operations":{}}`)
	write(filepath.Join(home, "bot-channels", "connections.json"), "[]")
	sel := ResolveAt(home, state, nil)
	if !sel.CodingEnabled() {
		t.Fatal("coding module must stay enabled")
	}
	for _, id := range []ID{Browser, Team, Scheduler, Bots} {
		if sel.Enabled(id) || sel.State(id).Installed {
			t.Fatalf("%s installed from empty legacy collections: %+v", id, sel.State(id))
		}
	}
	// A real browser profile is durable usage even without an operations ledger.
	if err := os.Remove(filepath.Join(state, "browser", "operations-v1.json")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(state, "browser", "profile", "Default", "Cookies"), "cookie-data")
	sel = ResolveAt(home, state, nil)
	if !sel.BrowserEnabled() || sel.State(Browser).Source != "legacy" {
		t.Fatalf("persisted browser profile was not recognized: %+v", sel.State(Browser))
	}
}

func TestWithEnabledNeverInstallsMissingModule(t *testing.T) {
	sel := ResolveAt(t.TempDir(), t.TempDir(), nil).WithEnabled(Browser, true)
	if sel.BrowserEnabled() {
		t.Fatal("WithEnabled installed an uninstalled module")
	}
	legacy := LegacySelection().WithEnabled(Team, false)
	if legacy.TeamEnabled() || !legacy.BrowserEnabled() || !legacy.CodingEnabled() {
		t.Fatalf("legacy narrow = %+v", legacy.States())
	}
}

func TestResolveCorruptStateFilesFailClosed(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	write := func(path string, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(state, "team", "roster.json"), `{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}`)
	write(filepath.Join(state, "heartbeat-tasks.json"), `{"tasks":[{"id":"task-1","enabled":true}]}`)
	write(filepath.Join(state, "browser", "operations-v1.json"), `{"version":1,"operations":{"op-1":{"id":"op-1","state":"executed"}}}`)
	write(filepath.Join(home, "bot-channels", "connections.json"), `[{"id":"bot-1","name":"Bot","provider":"telegram"}]`)

	assertOnlyCoding := func(label string, sel Selection) {
		t.Helper()
		if !sel.CodingEnabled() {
			t.Fatalf("%s: coding disabled", label)
		}
		for _, id := range []ID{Browser, Team, Scheduler, Bots} {
			if sel.Enabled(id) || sel.State(id).Installed {
				t.Fatalf("%s: %s resurrected from legacy markers: %+v", label, id, sel.State(id))
			}
		}
	}

	// Truncated lock file cannot prove which modules were uninstalled.
	lockPath := filepath.Join(home, "plugin-center.lock.json")
	write(lockPath, `{"version":1,"removed":["official/team"`)
	assertOnlyCoding("corrupt lock", ResolveAt(home, state, nil))

	// Unsupported lock version is equally untrusted.
	write(lockPath, `{"version":99,"entries":[],"removed":[]}`)
	assertOnlyCoding("unsupported lock version", ResolveAt(home, state, nil))

	// A valid lock restores legacy migration except for tombstoned modules.
	write(lockPath, `{"version":1,"entries":[],"removed":["official/scheduler"]}`)
	sel := ResolveAt(home, state, nil)
	if sel.SchedulerEnabled() {
		t.Fatal("uninstalled official scheduler was resurrected from legacy marker")
	}
	for _, id := range []ID{Browser, Team, Bots} {
		if !sel.Enabled(id) || sel.State(id).Source != "legacy" {
			t.Fatalf("%s legacy state = %+v enabled=%v", id, sel.State(id), sel.Enabled(id))
		}
	}

	// A corrupt plugin state file must not widen access via legacy markers.
	statePath := filepath.Join(home, "plugin-packages.json")
	write(statePath, `{"version":1,"plugins":[`)
	assertOnlyCoding("corrupt plugin state", ResolveAt(home, state, nil))

	// Repairing the plugin state restores legacy migration.
	write(statePath, `{"version":1,"plugins":[]}`)
	sel = ResolveAt(home, state, config.Default())
	if !sel.TeamEnabled() || sel.SchedulerEnabled() {
		t.Fatalf("repaired plugin state = %+v", sel.States())
	}
}
