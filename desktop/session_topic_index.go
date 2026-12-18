package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// Membership, lifecycle, groups and pins are known before reading headers.
// Build one set for group membership, including for the ungrouped view.
func admittedWorkspaceTopicMembers(req ProjectTopicPageRequest, state workspacestate.State, workspace workspacestate.Workspace) []string {
	grouped := req.GroupFilter == "group" || req.GroupFilter == "ungrouped"
	members := map[string]bool{}
	groups := req.groupAll
	if req.GroupFilter == "group" {
		groups = nil
		if req.groupSelected != nil {
			groups = []desktopGroup{*req.groupSelected}
		}
	}
	for _, group := range groups {
		for _, key := range group.SessionKeys {
			members[strings.TrimSpace(key)] = true
		}
	}
	ids := make([]string, 0)
	for _, id := range workspace.SessionIDs {
		if state.SessionStates[id].Lifecycle != workspacestate.Active || strings.HasPrefix(id, "desktop-team-") {
			continue
		}
		pin := state.Presentation[id].Pinned
		if req.pinnedOnly && !pin || req.ExcludePinned && pin {
			continue
		}
		if grouped && members[workspacestate.SessionKey(id)] != (req.GroupFilter == "group") {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// Capture each eligible summary once. Time and text filters run before row
// construction. The resulting order and display fields belong to the frozen
// snapshot so later pages can survive concurrent activity and title updates.
func (a *App) indexedWorkspaceTopics(ctx context.Context, req ProjectTopicPageRequest, reader workspaceSessionInfoReader, state workspacestate.State, workspace workspacestate.Workspace, org workspacestate.Organization) ([]ProjectNode, bool, error) {
	ids := admittedWorkspaceTopicMembers(req, state, workspace)
	if len(ids) == 0 {
		return []ProjectNode{}, true, ctx.Err()
	}
	service := a.desktopSessionService("")
	topics := workspace.TopicOwners(state.Presentation)
	ranks := org.ManualRanks()
	needle := strings.ToLower(strings.TrimSpace(req.Query))
	cutoff := projectTopicTimeCutoff(req)
	nodes := make([]ProjectNode, 0, min(len(ids), 200))
	complete := true
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		info, err := reader.Summary(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
		if errors.Is(err, session.ErrSessionNotFound) {
			continue
		}
		if err != nil || info.SessionID != id || info.MetadataStatus == session.MetadataFailed {
			complete = false
			continue
		}
		if cutoff > 0 && max(unixMillis(info.CreatedAt), unixMillis(info.UpdatedAt)) < cutoff {
			continue
		}
		presentation := state.Presentation[id]
		title := a.localizedTopicTitle(sessionDisplayTitle(info, presentation))
		if needle != "" && !strings.Contains(strings.ToLower(title+"\n"+info.Preview+"\n"+id), needle) {
			continue
		}
		metadata := workspacestate.SessionMetadata{
			Workspace: workspace, Presentation: presentation, State: state.SessionStates[id],
			ManualRank: -1, UniqueWorkspaceTopic: topics[presentation.TopicID] == id,
		}
		if rank, ok := ranks[workspacestate.SessionKey(id)]; ok {
			metadata.ManualRank = rank
		}
		nodes = append(nodes, canonicalProjectSessionNode(service, metadata, info, title))
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	sort.SliceStable(nodes, func(i, j int) bool { return projectTopicLess(nodes[i], nodes[j], req.SortMode, org.ManualOrderEnabled) })
	return nodes, complete, nil
}
