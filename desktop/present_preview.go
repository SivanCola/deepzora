package service

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"
)

// workspacePreviewOrigin owns the unprivileged loopback resource origin used
// by workspace file previews. Access is limited by the random, short-lived
// media capability embedded in each URL.
type workspacePreviewOrigin struct {
	mu       sync.Mutex
	origin   string
	listener net.Listener
	server   *http.Server
}

func newWorkspacePreviewOrigin() *workspacePreviewOrigin { return &workspacePreviewOrigin{} }

func (a *App) stopWorkspacePreviewOrigin() {
	if a == nil {
		return
	}
	a.mu.Lock()
	p := a.presentPreview
	a.mu.Unlock()
	if p == nil {
		return
	}
	p.mu.Lock()
	server := p.server
	p.server = nil
	p.listener = nil
	p.origin = ""
	p.mu.Unlock()
	if server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}
