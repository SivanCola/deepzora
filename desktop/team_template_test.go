package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/teamroster"
)

func templateApp(t *testing.T) *App {
	t.Helper()
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
	a := NewApp()
	a.ctx = t.Context()
	installNoopRuntimeEvents(a)
	t.Cleanup(func() {
		if err := a.stopTeamHost(); err != nil {
			t.Error(err)
		}
	})
	return a
}

func reviewTemplate() ApplyTeamTemplateRequest {
	return ApplyTeamTemplateRequest{Template: "review", Name: "Code review", Notice: "Review the diff",
		RequestID: "choose-code-review", AdminIndex: 1, Mode: "admin", ConfirmManager: true,
		Members: []TeamTemplateMember{
			{Name: "Builder", Role: "Implementer", Permission: "workspace-write", InitialModel: "example/a"},
			{Name: "Reviewer", Role: "Check changes", Instructions: "Report concrete risks.", Permission: "read-only"},
		}}
}

func TestApplyTeamTemplateIsAtomicRetryableAndDoesNotStartWork(t *testing.T) {
	a := templateApp(t)
	req := reviewTemplate()
	req.Folder = t.TempDir()
	req.Members[0].Folder = t.TempDir()
	got, err := a.ApplyTeamTemplate(req)
	if err != nil || got.Outcome != "applied" {
		t.Fatalf("%v %v", got, err)
	}
	r := got.View.Roster
	if len(r.Agents) != 2 || len(r.Groups) != 1 || r.Revision != 1 || len(got.View.Seats) != 0 {
		t.Fatal("not a single roster change")
	}
	group := r.Groups[0]
	if got.TargetID != group.ID || group.Admin != r.Agents[1].ID || group.Members[0] != r.Agents[0].ID || group.Members[1] != group.Admin || group.Folder != req.Folder || group.Mode != "admin" {
		t.Fatal("wrong group")
	}
	for i, member := range r.Agents {
		if member.Main != (i == 1) || member.CreatedBy != "user" || member.Folder != req.Members[i].Folder || member.Permission != req.Members[i].Permission || member.InitialModel != req.Members[i].InitialModel || member.SessionPath != "" || member.Preset != nil {
			t.Fatal("lost settings or unexpected authority")
		}
	}
	if len(group.MemberSessions) != 0 {
		t.Fatal("created group sessions")
	}
	if secrets, _ := a.GetTeamSecrets(); len(secrets.Secrets) != 0 || len(secrets.Requests) != 0 {
		t.Fatal("created secret grant")
	}
	if next, err := a.ApplyTeamTemplate(req); err != nil || next.TargetID != got.TargetID || next.View.Roster.Revision != 1 {
		t.Fatal("duplicate on retry")
	}
	req.Notice = "other"
	if next, _ := a.ApplyTeamTemplate(req); next.Reason != "request_reused" {
		t.Fatal("changed request replayed")
	}
	req.RequestID = "stale-code-review"
	if next, _ := a.ApplyTeamTemplate(req); next.Reason != "conflict" {
		t.Fatal("stale template created")
	}
	req.ExpectedRevision = 1
	req.ConfirmManager = false
	if next, _ := a.ApplyTeamTemplate(req); next.Reason != "name_taken" || len(next.View.Roster.Agents) != 2 {
		t.Fatal("duplicate names accepted")
	}
}

func TestApplyTeamTemplateRejectsConflictsAndEscalations(t *testing.T) {
	a := templateApp(t)
	mutations := []func(*ApplyTeamTemplateRequest){
		func(q *ApplyTeamTemplateRequest) { q.Template = "unknown" },
		func(q *ApplyTeamTemplateRequest) { q.ConfirmManager = false },
		func(q *ApplyTeamTemplateRequest) { q.Members[1].Permission = "danger-full-access" },
		func(q *ApplyTeamTemplateRequest) { q.AdminIndex = 3 },
		func(q *ApplyTeamTemplateRequest) { q.Mode = "silent" },
		func(q *ApplyTeamTemplateRequest) { q.Members[1].Name = "  BUILDER " },
		func(q *ApplyTeamTemplateRequest) { q.Members[1].Folder = "../private" },
		func(q *ApplyTeamTemplateRequest) { q.Folder = "relative" },
		func(q *ApplyTeamTemplateRequest) { q.Folder = filepath.Join(t.TempDir(), "missing") },
		func(q *ApplyTeamTemplateRequest) { q.Members[1].Role = " " },
		func(q *ApplyTeamTemplateRequest) { q.Members[1].InitialModel = "unsafe\nmodel" },
		func(q *ApplyTeamTemplateRequest) { q.Members = q.Members[:1] },
		func(q *ApplyTeamTemplateRequest) { q.Notice = strings.Repeat("x", teamroster.MaxNoticeRunes+1) },
	}
	for i, change := range mutations {
		req := reviewTemplate()
		change(&req)
		res, err := a.ApplyTeamTemplate(req)
		if err != nil || res.Outcome != "rejected" || len(res.View.Roster.Agents) != 0 || res.View.Roster.Revision != 0 {
			t.Fatalf("case %d partially applied: %v %v", i, res, err)
		}
	}
}

func TestApplyTeamTemplateToExistingRosterKeepsAuthorityAndLimits(t *testing.T) {
	a, id := newMemoryTeamApp(t)
	for i, kind := range []string{"software", "design", "research"} {
		req := reviewTemplate()
		req.ConfirmManager = false
		req.Template = kind
		req.Mode = "everyone"
		req.Name = kind
		req.RequestID = "create-" + kind
		req.Members = append(req.Members, TeamTemplateMember{Name: "Analyst", Role: "analyze", Permission: "read-only"})
		for j := range req.Members {
			req.Members[j].Name += fmt.Sprint(i)
		}
		req.ExpectedRevision = uint64(i + 1)
		result, err := a.ApplyTeamTemplate(req)
		if err != nil || result.Outcome != "applied" || len(result.View.Roster.Agents) != 1+3*(i+1) {
			t.Fatal("apply failed", kind, result.Reason, err)
		}
		for _, m := range result.View.Roster.Agents {
			if m.Main != (m.ID == id) {
				t.Fatal("conferred extra management rights")
			}
		}
	}
	req := reviewTemplate()
	req.ConfirmManager = false
	if err := validateTeamTemplate(req, &teamroster.Roster{Agents: make([]teamroster.Agent, 31)}); !errors.Is(err, teamroster.ErrAgentCapacity) {
		t.Fatal("member capacity not enforced")
	}
	if err := validateTeamTemplate(req, &teamroster.Roster{Agents: make([]teamroster.Agent, 1), Groups: make([]teamroster.Group, 16)}); !errors.Is(err, teamroster.ErrGroupCapacity) {
		t.Fatal("group capacity not enforced")
	}
}
