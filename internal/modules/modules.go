// Package modules resolves the preinstalled coding module and optional
// official module availability for one Deepzora home.
package modules

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

// ID names a product module.
type ID string

const (
	Coding    ID = "coding"
	Browser   ID = "browser"
	Team      ID = "team"
	Scheduler ID = "scheduler"
	Bots      ID = "bots"
)

var All = []ID{Coding, Browser, Team, Scheduler, Bots}

// State is one resolved module's availability.
type State struct {
	ID        ID
	Installed bool
	Enabled   bool
	Source    string // "builtin", "plugincenter:<id>", "legacy", or "missing"
}

// Selection is an immutable per-instance module decision.
type Selection struct {
	states map[ID]State
}

// LegacySelection enables every module, preserving direct boot.Build callers
// and tests that do not opt into module resolution.
func LegacySelection() Selection {
	states := map[ID]State{}
	for _, id := range All {
		states[id] = State{ID: id, Installed: true, Enabled: true, Source: "legacy"}
	}
	return Selection{states: states}
}

// AllEnabled reports whether every module is enabled (legacy compatibility).
func (s Selection) AllEnabled() bool {
	for _, id := range All {
		if !s.Enabled(id) {
			return false
		}
	}
	return true
}

// Enabled reports whether module id is installed and enabled. Bots shares the
// team member identity, so it also requires the team module to be enabled.
func (s Selection) Enabled(id ID) bool {
	if s.states == nil {
		return false
	}
	st, ok := s.states[id]
	if !ok || !st.Installed || !st.Enabled {
		return false
	}
	if id == Bots {
		team, ok := s.states[Team]
		return ok && team.Installed && team.Enabled
	}
	return true
}

// State returns the full resolved state for id.
func (s Selection) State(id ID) State {
	if s.states == nil {
		return State{ID: id, Source: "missing"}
	}
	if st, ok := s.states[id]; ok {
		return st
	}
	return State{ID: id, Source: "missing"}
}

// States returns every module state in All order.
func (s Selection) States() []State {
	out := make([]State, 0, len(All))
	for _, id := range All {
		st := s.State(id)
		if id == Bots && st.Enabled && !s.Enabled(Bots) {
			st.Enabled = false
		}
		out = append(out, st)
	}
	return out
}

func (s Selection) CodingEnabled() bool    { return s.Enabled(Coding) }
func (s Selection) BrowserEnabled() bool   { return s.Enabled(Browser) }
func (s Selection) TeamEnabled() bool      { return s.Enabled(Team) }
func (s Selection) SchedulerEnabled() bool { return s.Enabled(Scheduler) }
func (s Selection) BotsEnabled() bool      { return s.Enabled(Bots) }

// OfficialModuleName maps a module id to the official plugin package name.
func OfficialModuleName(id ID) string { return string(id) }

// OfficialArtifactID maps a module id to its official artifact id.
func OfficialArtifactID(id ID) string { return "official/" + string(id) }

func configOverride(cfg *config.Config, id ID) *bool {
	if cfg == nil {
		return nil
	}
	switch id {
	case Coding:
		return cfg.Modules.Coding
	case Browser:
		return cfg.Modules.Browser
	case Team:
		return cfg.Modules.Team
	case Scheduler:
		return cfg.Modules.Scheduler
	case Bots:
		return cfg.Modules.Bots
	}
	return nil
}

// Resolve reads the home's installed plugin state, legacy usage markers, and
// user configuration. StateDir is the support/state directory that holds
// desktop team, heartbeat, and browser records (config.MemoryUserDir()).
func Resolve(home string, cfg *config.Config) Selection {
	return ResolveAt(home, config.MemoryUserDir(), cfg)
}

// ResolveAt is Resolve with an explicit state directory for embedded instances.
func ResolveAt(home, stateDir string, cfg *config.Config) Selection {
	installed := map[ID]pluginpkg.InstalledPlugin{}
	pluginStateOK := true
	if st, err := pluginpkg.LoadState(home); err == nil {
		for _, p := range st.Plugins {
			if !strings.HasPrefix(p.Source, "plugincenter:") {
				continue
			}
			id := ID(p.Name)
			if id != Coding && id != Browser && id != Team && id != Scheduler && id != Bots {
				continue
			}
			installed[id] = p
		}
	} else {
		// A present-but-unreadable state file cannot prove which modules were
		// installed and disabled; fail closed below instead of resurrecting
		// them from legacy usage markers.
		pluginStateOK = false
	}
	removed, tombstonesOK := removedOfficialModules(home)
	states := map[ID]State{}
	for _, id := range All {
		state := State{ID: id}
		if id == Coding {
			state.Installed = true
			state.Enabled = true
			state.Source = "builtin"
		}
		if p, ok := installed[id]; ok {
			state.Installed = true
			state.Enabled = p.Enabled
			if state.Enabled && p.HasRecordedAuthorization() {
				satisfied := p.AuthorizationCovers(pluginpkg.PermissionBasic)
				if pkg, _, err := pluginpkg.ParseDir(pluginpkg.ResolveRoot(home, p.Root)); err == nil {
					satisfied = (pluginpkg.InstalledPackage{Package: pkg, Installed: p}).AuthorizationSatisfied()
				}
				if !satisfied {
					state.Enabled = false
				}
			}
			state.Source = p.Source
		} else if id != Coding && pluginStateOK && tombstonesOK && !removed[OfficialArtifactID(id)] && legacyUsed(home, stateDir, cfg, id) {
			// Existing installations keep modules they already used after the
			// module system is introduced, without requiring a reinstall.
			state.Installed = true
			state.Enabled = true
			state.Source = "legacy"
		}
		// User configuration may narrow availability, never widen an
		// uninstalled or disabled module.
		if override := configOverride(cfg, id); override != nil && !*override {
			state.Enabled = false
		}
		if !state.Installed {
			state.Enabled = false
			if state.Source == "" {
				state.Source = "missing"
			}
		}
		states[id] = state
	}
	if bots, ok := states[Bots]; ok && bots.Enabled {
		if team, ok := states[Team]; !ok || !team.Installed || !team.Enabled {
			bots.Enabled = false
			states[Bots] = bots
		}
	}
	return Selection{states: states}
}

// legacyUsed detects durable traces of modules used before installation state
// existed. It reads only file names so the module package stays independent of
// optional module implementations.
func legacyUsed(home, stateDir string, cfg *config.Config, id ID) bool {
	stateDir = strings.TrimSpace(stateDir)
	home = strings.TrimSpace(home)
	switch id {
	case Browser:
		if cfg != nil && cfg.Browser.Enabled {
			return true
		}
		if stateDir == "" {
			return false
		}
		return legacyBrowserUsed(stateDir)
	case Team:
		if stateDir == "" {
			return false
		}
		return legacyJSONCollectionNonEmpty(filepath.Join(stateDir, "team", "roster.json"), "agents", "groups")
	case Scheduler:
		if stateDir == "" {
			return false
		}
		return legacyJSONCollectionNonEmpty(filepath.Join(stateDir, "heartbeat-tasks.json"), "tasks")
	case Bots:
		if home == "" {
			return false
		}
		return legacyJSONCollectionNonEmpty(filepath.Join(home, "bot-channels", "connections.json"), "")
	}
	return false
}

func legacyBrowserUsed(stateDir string) bool {
	browserDir := filepath.Join(stateDir, "browser")
	if info, err := os.Stat(browserDir); err != nil || !info.IsDir() {
		return false
	}
	if legacyJSONCollectionNonEmpty(filepath.Join(browserDir, "operations-v1.json"), "operations") {
		return true
	}
	// A persisted browser profile contains real user browsing state (default
	// browser control being enabled alone creates no profile data).
	profile := filepath.Join(browserDir, "profile")
	found := false
	_ = filepath.WalkDir(profile, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, statErr := entry.Info(); statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// legacyJSONCollectionNonEmpty treats only non-empty arrays, named non-empty
// array fields, or (for a single empty field selector) a non-empty top-level
// array/object as evidence of prior module use. Empty placeholder files created
// by defaults or earlier shells must not install optional modules.
func legacyJSONCollectionNonEmpty(path string, fields ...string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if len(fields) == 0 || (len(fields) == 1 && strings.TrimSpace(fields[0]) == "") {
		var array []json.RawMessage
		if json.Unmarshal(raw, &array) == nil {
			return len(array) > 0
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) == nil {
			return len(object) > 0
		}
		return false
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return false
	}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		member, ok := object[field]
		if !ok {
			continue
		}
		var array []json.RawMessage
		if json.Unmarshal(member, &array) == nil && len(array) > 0 {
			return true
		}
		var nested map[string]json.RawMessage
		if json.Unmarshal(member, &nested) == nil && len(nested) > 0 {
			return true
		}
	}
	return false
}

// WithEnabled returns a copy with one module narrowed to enabled/disabled.
// Disabling an uninstalled module keeps it disabled; enabling never installs.
func (s Selection) WithEnabled(id ID, enabled bool) Selection {
	out := make(map[ID]State, len(s.states)+1)
	for k, v := range s.states {
		out[k] = v
	}
	st := out[id]
	st.ID = id
	if st.Source == "" {
		st.Source = "missing"
	}
	st.Enabled = enabled && st.Installed
	out[id] = st
	return Selection{states: out}
}

// removedOfficialModules reads plugincenter's uninstall tombstones so leftover
// usage files from an old home do not resurrect a module the user uninstalled.
// The second result is false when the lock file exists but cannot be read or
// parsed; callers must fail closed and skip legacy auto-migration in that case.
func removedOfficialModules(home string) (map[string]bool, bool) {
	out := map[string]bool{}
	home = strings.TrimSpace(home)
	if home == "" {
		return out, false
	}
	raw, err := os.ReadFile(filepath.Join(home, "plugin-center.lock.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, true
		}
		return out, false
	}
	var state struct {
		Version int      `json:"version"`
		Removed []string `json:"removed"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return out, false
	}
	if state.Version != 0 && state.Version != 1 {
		return out, false
	}
	for _, id := range state.Removed {
		out[id] = true
	}
	return out, true
}
