package service

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/eventwire"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/tool"
	"github.com/SivanCola/deepzora/internal/transcript"
)

// Follow snapshots and deltas carry the ordered prompt identity but deliberately
// omit its arguments. Only enrich a matching, still pending human decision.
// Copy the shared projection nodes before attaching any desktop-only data.
func attachTeamReviews(result *control.TranscriptFollowResponse, source func() control.Approvals) {
	attachTeamReviewsWithMask(result, source, secrets.Masker())
}

func attachTeamReviewsWithMask(result *control.TranscriptFollowResponse, source func() control.Approvals, mask *secrets.Mask) {
	var pending map[string]event.Approval
	enrich := func(w *eventwire.Event) *eventwire.Event {
		if w == nil || w.Approval == nil {
			return w
		}
		a := *w.Approval
		if !a.Fresh || (a.Tool != control.TeamMemoryApprovalTool && a.Tool != control.TeamChangeApprovalTool) {
			return w
		}
		if pending == nil {
			pending = make(map[string]event.Approval)
			if ctrl := source(); ctrl != nil {
				ctrl.ReplayPendingPromptsTo(event.FuncSink(func(e event.Event) {
					if e.Kind == event.ApprovalRequest && e.Approval.Fresh {
						pending[e.Approval.ID] = e.Approval
					}
				}))
			}
		}
		p, ok := pending[a.ID]
		if !ok || p.Tool != a.Tool || p.TurnID != a.TurnID || p.Generation != a.Generation || p.PermissionRevision != a.PermissionRevision || p.Subject != a.Subject {
			return w
		}
		a.TeamReview = teamReviewFieldsWithMask(p, mask)
		copy := *w
		copy.Approval = &a
		return &copy
	}
	runtime := func(r *transcript.Runtime) *transcript.Runtime {
		if r == nil || len(r.PendingEvents) == 0 {
			return r
		}
		out := *r
		out.PendingEvents = slices.Clone(r.PendingEvents)
		for i := range out.PendingEvents {
			out.PendingEvents[i] = *enrich(&out.PendingEvents[i])
		}
		return &out
	}
	if snapshot := result.Snapshot; snapshot != nil && len(snapshot.Runtime.PendingEvents) > 0 {
		out := *snapshot
		out.Runtime = *runtime(&snapshot.Runtime)
		result.Snapshot = &out
	}
	for i := range result.Changes {
		change := &result.Changes[i]
		change.Event = enrich(change.Event)
		change.Runtime = runtime(change.Runtime)
	}
}

var teamReviewID = regexp.MustCompile(`^(?:[ag]-[0-9a-f]{16}|mem-[0-9a-f]{32})$`)

// Review the exact pending change, even after replay. The renderer receives
// only the visible fields and has no way to modify the approved payload.
func teamReviewFields(a event.Approval) []eventwire.TeamReviewField {
	return teamReviewFieldsWithMask(a, secrets.Masker())
}

func teamReviewFieldsWithMask(a event.Approval, mask *secrets.Mask) []eventwire.TeamReviewField {
	if !a.Fresh {
		return nil
	}
	var out []eventwire.TeamReviewField
	add := func(key, value string) {
		// The generic opaque-token matcher would obscure the roster key
		// the renderer needs to resolve the target of this exact action.
		if (key != "agent" && key != "scope" && key != "memoryID") || !teamReviewID.MatchString(value) {
			value = secrets.RedactCredentials(value)
		}
		out = append(out, eventwire.TeamReviewField{Key: key, Value: mask.String(value)})
	}
	switch a.Tool {
	case control.TeamMemoryApprovalTool:
		var args struct {
			Agent  string
			Change tool.TeamSharedMemoryRequest
		}
		if json.Unmarshal(a.RawInput, &args) != nil {
			return nil
		}
		input := args.Change
		if input.Operation != "save" && input.Operation != "archive" {
			return nil
		}
		add("agent", args.Agent)
		add("scope", input.Group)
		if input.ID != "" {
			add("memoryID", input.ID)
		}
		if input.Operation == "archive" {
			add("operation", "archive")
		} else {
			add("operation", "save")
			if input.Name != "" {
				add("name", input.Name)
			}
			if input.Type != "" {
				add("type", input.Type)
			}
			add("description", input.Description)
			add("body", input.Body)
		}
	case control.TeamChangeApprovalTool:
		var args struct {
			Agent   string
			Changes *tool.TeamAgentSpec
			Field   string
			To      string
		}
		if json.Unmarshal(a.RawInput, &args) != nil {
			return nil
		}
		add("agent", args.Agent)
		if change := args.Changes; change != nil {
			for _, field := range []struct {
				key   string
				value *string
			}{
				{"name", change.Name}, {"role", change.Role}, {"instructions", change.Instructions},
				{"model", change.Model}, {"folder", change.Folder}, {"glyph", change.Glyph}, {"color", change.Color},
			} {
				if field.value != nil {
					add(field.key, *field.value)
				}
			}
		} else if args.Field == "folder" {
			add("folder", args.To)
		} else {
			return nil
		}
	}
	return out
}
