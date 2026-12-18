package config

import (
	"fmt"
	"strings"
)

func modulesConfigEmpty(m ModulesConfig) bool {
	return m.Coding == nil && m.Browser == nil && m.Team == nil && m.Scheduler == nil && m.Bots == nil
}

// renderModulesConfig writes explicit user module switches. Nil keeps the
// default (coding preinstalled; optional modules require installation).
func renderModulesConfig(b *strings.Builder, m ModulesConfig) {
	if modulesConfigEmpty(m) {
		return
	}
	b.WriteString("[modules]   # user-global; false disables, true never installs or widens\n")
	write := func(key string, value *bool) {
		if value != nil {
			fmt.Fprintf(b, "%s = %t\n", key, *value)
		}
	}
	write("coding", m.Coding)
	write("browser", m.Browser)
	write("team", m.Team)
	write("scheduler", m.Scheduler)
	write("bots", m.Bots)
	b.WriteString("\n")
}
