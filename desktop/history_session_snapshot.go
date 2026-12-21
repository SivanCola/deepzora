package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

type historySessionOwner struct {
	workspaceID, root, version string
	contentPresent             bool
	generation                 string
}

type historySessionFilter struct {
	text, timeFilter string
	now              time.Time
}

func (f historySessionFilter) matches(id, title, preview, topic string, updated int64) bool {
	return historyTimeMatchesAt(updated, f.timeFilter, f.now) &&
		(f.text == "" || strings.Contains(strings.ToLower(title+"\n"+preview+"\n"+topic+"\n"+id), f.text))
}

// A rejected summary needs no generation check or frozen sorting row. Verify
// retained rows again after observing their generation to catch replacements.
func (f historySessionFilter) preflight(ctx context.Context, query *session.Query, ref session.SessionRef, presentation workspacestate.Presentation) (skip, partial bool) {
	if f.text == "" && (f.timeFilter == "" || f.timeFilter == "all") {
		return false, false
	}
	candidate, err := query.Summary(ctx, ref)
	if err != nil {
		return false, false
	}
	title, _ := sessionDisplayTitle(candidate, presentation)
	return !f.matches(ref.SessionID, title, candidate.Preview, presentation.Title, unixMillis(candidate.UpdatedAt)), candidate.MetadataStatus != session.MetadataReady
}

// buildHistorySessionSnapshot freezes current metadata and ordering. It never
// opens a controller or reads a transcript to repair historical catalog rows.
func (a *App) buildHistorySessionSnapshot(ctx context.Context, store *readSnapshotStore, snap *readSnapshot, req HistorySessionPageRequest, active string) error {
	snapshot, err := a.historyRegistrySnapshot(ctx)
	if err != nil {
		return err
	}
	versions := snapshot.ReadVersions()
	query := a.desktopSessionService("").Query()
	overlays := a.catalogSessionRuntimeOverlays()
	owners := map[string]historySessionOwner{}
	rows := []SessionMeta{}
	meta := HistorySessionPage{Revision: snapshot.Generation()}
	filter := historySessionFilter{text: strings.ToLower(strings.TrimSpace(req.Query)), timeFilter: req.TimeFilter, now: time.Now()}
	for workspace := range snapshot.Workspaces() {
		scope := "project"
		if workspace.ID == workspacestate.GlobalWorkspaceID {
			scope = "global"
		}
		if req.Scope != "" && req.Scope != "all" && req.Scope != scope {
			continue
		}
		if req.WorkspaceRoot != "" && !sameProjectRoot(req.WorkspaceRoot, workspace.Root) {
			continue
		}
		for id, lifecycle := range snapshot.Members(workspace.ID) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if lifecycle != workspacestate.Active {
				continue
			}
			route := sessionRoute(id)
			overlay := overlays[sessionRuntimeKey(route)]
			if !historyStatusMatches(req.Status, overlay.open, route == active) {
				continue
			}
			ref := session.SessionRef{HostID: localDesktopHostID, SessionID: id}
			presentation := snapshot.Session(id).Presentation
			if skip, partial := filter.preflight(ctx, query, ref, presentation); skip {
				meta.Partial = meta.Partial || partial
				continue
			}
			generation, generationErr := query.SummaryGeneration(ctx, ref)
			info, err := query.Summary(ctx, ref)
			if err == nil {
				err = generationErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			contentPresent := err == nil
			if err != nil {
				info = session.SessionInfo{SessionID: id, Error: err.Error(), MetadataStatus: session.MetadataFailed}
			}
			title, _ := sessionDisplayTitle(info, presentation)
			row := SessionMeta{Path: route, SessionID: id, HostID: localDesktopHostID, Codec: info.Codec,
				Preview: info.Preview, Title: title, Turns: info.Turns, TurnsState: "valid",
				CreatedAt: unixMillis(info.CreatedAt), LastActivityAt: unixMillis(info.UpdatedAt), Current: route == active,
				Open: overlay.open, Scope: scope, WorkspaceRoot: workspace.Root, TopicID: presentation.TopicID, TopicTitle: presentation.Title}
			if info.MetadataStatus != session.MetadataReady {
				row.TurnsState = "unknown"
				meta.Partial = true
			}
			if info.Error != "" {
				row.Error, row.TurnsState = info.Error, "corrupt"
			}
			if !filter.matches(id, row.Title, row.Preview, row.TopicTitle, row.LastActivityAt) {
				continue
			}
			body, err := json.Marshal(row)
			if err != nil {
				return err
			}
			// Reserve the temporary sorting row and its lifecycle fence before
			// retaining it. The snapshot's ordinary quota also bounds this build.
			if err := store.reserve(snap, int64(len(body)+512)); err != nil {
				return err
			}
			rows = append(rows, row)
			owners[id] = historySessionOwner{workspaceID: workspace.ID, root: workspace.Root, version: versions.Session(id), contentPresent: contentPresent, generation: generation}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].LastActivityAt != rows[j].LastActivityAt {
			return rows[i].LastActivityAt > rows[j].LastActivityAt
		}
		return rows[i].SessionID < rows[j].SessionID
	})
	for _, row := range rows {
		if err := store.append(ctx, snap, row); err != nil {
			return err
		}
	}
	snap.validate = a.historySessionListFence(query, owners)
	snap.metadata, err = json.Marshal(meta)
	return err
}

func (a *App) historySessionListFence(query *session.Query, owners map[string]historySessionOwner) func(context.Context) error {
	return func(ctx context.Context) error {
		current, err := a.workspaceRegistry().VerifySnapshot(ctx)
		if err != nil {
			return err
		}
		for id, owner := range owners {
			if err := ctx.Err(); err != nil {
				return err
			}
			member := current.Session(id)
			if member.OwnershipConflict || member.Workspace.ID != owner.workspaceID || member.Workspace.Root != owner.root || current.ReadVersions().Session(id) != owner.version {
				return snapshotStale("lifecycle_changed")
			}
			if !owner.contentPresent {
				continue
			}
			generation, err := query.SummaryGeneration(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
			if err != nil {
				if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, session.ErrStaleGeneration) {
					return snapshotStale("lifecycle_changed")
				}
				return err
			}
			if generation != owner.generation {
				return snapshotStale("lifecycle_changed")
			}
		}
		return nil
	}
}
