// Package frontend embeds the built Web workbench assets under dist for CLI serving.
package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var assets embed.FS

// Dist returns the static Web root with index.html at its root.
func Dist() (fs.FS, error) { return fs.Sub(assets, "dist") }
