package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/eventwire"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/transcript"
)

type pendingTeamReview struct {
	control.Approvals
	approval event.Approval
}

func (p pendingTeamReview) ReplayPendingPromptsTo(sink event.Sink) {
	sink.Emit(event.Event{Kind: event.ApprovalRequest, Approval: p.approval})
}

func TestDesktopTeamReviewUsesMatchingPendingIdentityOnly(t *testing.T) {
	a := event.Approval{ID: "1", Tool: control.TeamMemoryApprovalTool, Fresh: true, TurnID: "turn", Generation: 7,
		PermissionRevision: 3, Subject: "group:g-0000000000000002",
		RawInput: json.RawMessage(`{"agent":"a-0000000000000001","rosterRevision":3,"change":{"operation":"save","group":"g-0000000000000002","description":"language","body":"Use Chinese","ignored":"not-for-display"}}`)}
	e := event.Event{Kind: event.ApprovalRequest, Approval: a}
	w := eventwire.ToWire(e)
	if w.Approval.TeamReview != nil {
		t.Fatal("review escaped through a shared wire projection")
	}
	want := []eventwire.TeamReviewField{{Key: "agent", Value: "a-0000000000000001"}, {Key: "scope", Value: "g-0000000000000002"}, {Key: "operation", Value: "save"}, {Key: "description", Value: "language"}, {Key: "body", Value: "Use Chinese"}}
	if got := toWireTab(e, "team").Approval.TeamReview; !slices.Equal(got, want) {
		t.Fatalf("wrong live review: %+v", got)
	}
	snapshot := &transcript.Snapshot{Runtime: transcript.Runtime{PendingEvents: []eventwire.Event{w}}}
	result := control.TranscriptFollowResponse{FollowResponse: transcript.FollowResponse{Snapshot: snapshot, Changes: []transcript.Change{{Event: &w, Runtime: &snapshot.Runtime}}}}
	other := a
	other.TurnID = "stale"
	attachTeamReviews(&result, func() control.Approvals { return pendingTeamReview{approval: other} })
	if result.Snapshot.Runtime.PendingEvents[0].Approval.TeamReview != nil {
		t.Fatal("borrowed details from a different turn")
	}
	reads := 0
	attachTeamReviews(&result, func() control.Approvals { reads++; return pendingTeamReview{approval: a} })
	for _, got := range []*eventwire.Approval{result.Snapshot.Runtime.PendingEvents[0].Approval, result.Changes[0].Event.Approval, result.Changes[0].Runtime.PendingEvents[0].Approval} {
		if !slices.Equal(got.TeamReview, want) {
			t.Fatalf("wrong follow review: %+v", got.TeamReview)
		}
	}
	if reads != 1 || w.Approval.TeamReview != nil || snapshot.Runtime.PendingEvents[0].Approval.TeamReview != nil {
		t.Fatal("changed a shared projection or sampled more than once")
	}
}

func TestDesktopTeamReviewUsesInstancePolicyMask(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "bot-channels")
	for _, dir := range []string{dirA, dirB} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	own := secrets.Labeled{Label: "REVIEW_OWN", Value: "reviewownedsecretvalue"}
	other := secrets.Labeled{Label: "REVIEW_OTHER", Value: "reviewothersecretvalue"}
	t.Cleanup(func() { secrets.ForgetValues([]secrets.Labeled{own, other}) })
	secrets.RememberBotChannelValues(dirA, []secrets.Labeled{own})
	secrets.RememberBotChannelValues(dirB, []secrets.Labeled{other})
	policy := secrets.NewPolicy(false, false, nil)
	policy.AddHostSecretPaths(dirA)
	mask := secrets.MaskerFor(policy)
	raw, _ := json.Marshal(map[string]any{
		"agent": "a-0000000000000001", "rosterRevision": 3,
		"change": map[string]any{"operation": "save", "group": "g-0000000000000002", "description": own.Value, "body": other.Value},
	})
	a := event.Approval{Tool: control.TeamMemoryApprovalTool, Fresh: true, RawInput: raw}
	fields := teamReviewFieldsWithMask(a, mask)
	encoded, _ := json.Marshal(fields)
	if strings.Contains(string(encoded), own.Value) || !strings.Contains(string(encoded), "[secret:REVIEW_OWN]") || !strings.Contains(string(encoded), other.Value) {
		t.Fatalf("review fields = %s", encoded)
	}
	wire := toWireTabWithMask(event.Event{Kind: event.ApprovalRequest, Approval: a}, "team", mask)
	if wire.Approval == nil || !slices.Equal(wire.Approval.TeamReview, fields) {
		t.Fatalf("wire review = %+v", wire.Approval)
	}
}

func TestDesktopTeamReviewAllowsOnlyVisibleFields(t *testing.T) {
	a := event.Approval{Tool: control.TeamChangeApprovalTool, Fresh: true, RawInput: json.RawMessage(`{"agent":"Ada","changes":{"Role":"","Instructions":"password=should-not-appear","ignored":"raw-ignored"}}`)}
	fields := teamReviewFields(a)
	encoded, _ := json.Marshal(fields)
	if len(fields) != 3 || fields[1].Key != "role" || fields[1].Value != "" || strings.Contains(string(encoded), "raw-ignored") || strings.Contains(string(encoded), "should-not-appear") {
		t.Fatalf("unsafe or incomplete fields: %s", encoded)
	}
	a.Fresh = false
	if len(teamReviewFields(a)) != 0 {
		t.Fatal("not a fresh decision")
	}
	a.Fresh = true
	a.Tool = "unrelated"
	if len(teamReviewFields(a)) != 0 {
		t.Fatal("ordinary approval received a team preview")
	}
	a.Tool = control.TeamMemoryApprovalTool
	if len(teamReviewFields(a)) != 0 {
		t.Fatal("invalid change received a preview")
	}
}
