package control

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/config"
)

// Paths exposes the instance path layout for rebuilds; nil keeps legacy globals.
func (c *Controller) Paths() *config.InstancePaths {
	if c == nil {
		return nil
	}
	return c.paths
}

func (c *Controller) homeDir() string {
	if c != nil && c.paths != nil && c.paths.HomeDir != "" {
		return c.paths.HomeDir
	}
	return config.DeepzoraHomeDir()
}

func controllerCacheDir(paths *config.InstancePaths) string {
	if paths != nil && strings.TrimSpace(paths.CacheDir) != "" {
		return strings.TrimSpace(paths.CacheDir)
	}
	return config.CacheDir()
}

func (c *Controller) cacheDir() string {
	if c == nil {
		return config.CacheDir()
	}
	return controllerCacheDir(c.paths)
}

func (c *Controller) userHomeDir() string {
	if c != nil && c.userHome != "" {
		return c.userHome
	}
	if c != nil && c.paths != nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	return home
}

func (c *Controller) stateDir() string {
	if c != nil && c.paths != nil && c.paths.MemoryDir != "" {
		return c.paths.MemoryDir
	}
	return config.MemoryUserDir()
}

func (c *Controller) userConfigPath() string {
	if c != nil && c.paths != nil && c.paths.ConfigPath != "" {
		return c.paths.ConfigPath
	}
	return config.UserConfigPath()
}

func (c *Controller) agentPresetDirs(root string) agentpreset.Dirs {
	dirs := agentpreset.Dirs{}
	if root != "" {
		dirs.Project = filepath.Join(root, ".deepzora", "presets")
	}
	if home := c.homeDir(); home != "" {
		dirs.User = filepath.Join(home, "presets")
	}
	return dirs
}
