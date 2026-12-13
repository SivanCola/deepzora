package service

import (
	"context"
	"errors"
	"strings"
)

// ListProjectTopics reads current registered sessions.
func (a *App) ListProjectTopics(req ProjectTopicPageRequest) (ProjectTopicPage, error) {
	return a.unifiedProjectTopics(req)
}

// A request identifies one RPC. Queries and continuation pages use separate
// bindings so that coalesced readers can be dismissed individually.
func (a *App) beginSessionListRead(requestID string) (context.Context, func(), error) {
	parent := a.bootContext()
	id := strings.TrimSpace(requestID)
	if id == "" {
		return parent, func() {}, nil
	}
	ctx, cancel := context.WithCancel(parent)
	if _, exists := a.desktopSessions.listReads.LoadOrStore(id, cancel); exists {
		cancel()
		return nil, nil, errors.New("duplicate session list request")
	}
	return ctx, func() {
		a.desktopSessions.listReads.Delete(id)
		cancel()
	}, nil
}

// CancelSessionListRead retires one pending sidebar, history or search page.
func (a *App) CancelSessionListRead(requestID string) {
	if cancel, ok := a.desktopSessions.listReads.Load(strings.TrimSpace(requestID)); ok {
		cancel.(context.CancelFunc)()
	}
}
