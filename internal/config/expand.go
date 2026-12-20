package config

import (
	"os"
	"regexp"
	"strings"
)

// varRef matches ${VAR} and ${VAR:-default}: a shell-style reference with an
// optional ":-default" fallback used when the variable is unset or empty.
var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?\}`)

type envLookup func(string) (string, bool)

// ExpandVars substitutes ${VAR} / ${VAR:-default} references from the process
// environment. An unset variable with no default expands to "" (matching the
// MCP / Claude Code convention), so a missing secret yields an empty header
// rather than a literal "${TOKEN}" leaking onto the wire.
func ExpandVars(s string) string {
	return expandVarsWithLookup(s, func(name string) (string, bool) {
		v, ok := os.LookupEnv(name)
		return v, ok && v != ""
	})
}

func expandVarsWithLookup(s string, lookup envLookup) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return varRef.ReplaceAllStringFunc(s, func(m string) string {
		g := varRef.FindStringSubmatch(m)
		name, hasDefault, def := g[1], g[2] != "", g[3]
		if v, ok := lookup(name); ok {
			return v
		}
		if hasDefault {
			return def
		}
		return ""
	})
}

func scopedEnvLookup(scoped map[string]string) envLookup {
	return func(name string) (string, bool) {
		if v, ok := os.LookupEnv(name); ok {
			return v, v != ""
		}
		if v, ok := scoped[name]; ok && v != "" {
			return v, true
		}
		return "", false
	}
}

func injectedEnvLookup(lookup func(string) string) envLookup {
	if lookup == nil {
		return nil
	}
	return func(name string) (string, bool) {
		v := lookup(name)
		return v, v != ""
	}
}

// SetExpansionLookup replaces process environment reads for ${VAR} expansion
// on this configuration with lookup. Embedded instances pass their own
// host/instance lookup so config placeholders never consult process state.
// Nil restores the legacy scopedEnvLookup behavior.
func (c *Config) SetExpansionLookup(lookup func(string) string) {
	if c == nil {
		return
	}
	c.expansionLookup = lookup
	c.setHostHome(hostHomeFromLookup(lookup), true)
	c.syncExpansionLookup()
}

// ExpansionLookup returns the injected expansion lookup, or nil for legacy
// process-environment expansion.
func (c *Config) ExpansionLookup() func(string) string {
	if c == nil {
		return nil
	}
	return c.expansionLookup
}

func (c *Config) syncExpansionLookup() {
	if c == nil {
		return
	}
	for i := range c.Plugins {
		c.Plugins[i].expansionLookup = c.expansionLookup
	}
}

func (c *Config) variableLookup() envLookup {
	if c != nil && c.expansionLookup != nil {
		return injectedEnvLookup(c.expansionLookup)
	}
	var scoped map[string]string
	if c != nil {
		scoped = c.expansionEnv
	}
	return scopedEnvLookup(scoped)
}

func (c *Config) expandVars(s string) string {
	return expandVarsWithLookup(s, c.variableLookup())
}

// ExpandVars expands ${VAR} references using this config's bound lookup.
// Legacy configs keep process-environment expansion; instance configs bound via
// SetExpansionLookup never consult the process environment.
func (c *Config) ExpandVars(s string) string {
	return c.expandVars(s)
}

// expandHostVars expands ${VAR} for host-owned settings (sandbox paths, proxy
// credentials, writable-root checks). An injected instance lookup wins; legacy
// configs keep process-environment expansion and never consult workspace .env.
func (c *Config) expandHostVars(s string) string {
	if c != nil && c.expansionLookup != nil {
		return expandVarsWithLookup(s, injectedEnvLookup(c.expansionLookup))
	}
	return ExpandVars(s)
}

// WithExpansionLookup returns a copy of e bound to an explicit variable lookup
// for ExpandedPlugin. Embedded instances use it so entries built outside a
// loaded Config (for example install_source connectors) never read host env.
func (e PluginEntry) WithExpansionLookup(lookup func(string) string) PluginEntry {
	e.expansionLookup = lookup
	return e
}

// ExpandedPlugin returns a copy of e with ${VAR} references expanded across the
// command, args, env values, url, and header values — the fields Claude Code
// also expands. The entry itself is left untouched.
func (e PluginEntry) ExpandedPlugin() PluginEntry {
	if e.expansionLookup != nil {
		return e.expandedWithLookup(injectedEnvLookup(e.expansionLookup))
	}
	return e.expandedWithLookup(scopedEnvLookup(e.expansionEnv))
}

func (e PluginEntry) expandedWithLookup(lookup envLookup) PluginEntry {
	out := e
	out.Command = expandVarsWithLookup(e.Command, lookup)
	out.URL = expandVarsWithLookup(e.URL, lookup)
	if len(e.Args) > 0 {
		out.Args = make([]string, len(e.Args))
		for i, a := range e.Args {
			out.Args[i] = expandVarsWithLookup(a, lookup)
		}
	}
	out.Env = expandMap(e.Env, lookup)
	out.Headers = expandMap(e.Headers, lookup)
	return out
}

func expandMap(m map[string]string, lookup envLookup) map[string]string {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = expandVarsWithLookup(v, lookup)
	}
	return out
}
