package service

import (
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/worktree"
)

func tabUsesIsolatedWorktree(tab *WorkspaceTab) bool {
	return tab != nil && worktree.IsManagedPath(tab.WorkspaceRoot, config.DeliveryWorktreeDir())
}
