package service

import (
	"testing"
	"time"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/provider"
)

func TestRecentTopicOrderIndependentOfProjectPresentation(t *testing.T) {
	pinned := ProjectNode{TopicID: "pin", Pinned: true, CreatedAt: 200, LastActivityAt: 200}
	manual := ProjectNode{TopicID: "manual", SortOrder: 0, CreatedAt: 180, LastActivityAt: 300}
	latest := ProjectNode{TopicID: "active", SortOrder: 4, CreatedAt: 100, LastActivityAt: 400}
	if !projectTopicLess(latest, pinned, "recent", true) || !projectTopicLess(latest, manual, "recent", true) {
		t.Fatal("the recent view must order by activity even with pinned or manually ordered rows")
	}
	if !projectTopicLess(pinned, latest, "updated", true) || !projectTopicLess(manual, latest, "updated", true) {
		t.Fatal("the project view lost the user's custom order")
	}
}

func TestRecentProjectTopicsIncludeGroupsBeforeApplyingLimit(t *testing.T) {
	app, root, refs := canonicalOrganizationFixture(t, "recent", "old")
	key := workspacestate.SessionKey
	if err := setSessionOrderForTest(t, app, "project", root, []string{key("old"), key("recent")}); err != nil {
		t.Fatal(err)
	}
	if err := setSessionGroupsForTest(t, app, "project", root, []desktopGroup{
		{ID: "work", Title: "Work", SessionKeys: []string{key("recent")}},
	}); err != nil {
		t.Fatal(err)
	}
	ref := refs["old"]
	if err := app.SetSessionPinned(SessionSelector{Ref: &ref}, true); err != nil {
		t.Fatal(err)
	}
	// Activity must beat creation order, pinned state, and manual order, even
	// when both sessions were created in the same millisecond.
	runtime, ok := app.desktopSessionService("").Runtime(refs["recent"])
	if !ok {
		t.Fatal("missing current runtime")
	}
	time.Sleep(time.Millisecond)
	appendSessionTestMessage(t, runtime, "activity", provider.Message{ID: "activity", Role: provider.RoleUser, Content: "latest activity"})
	for _, tc := range []struct{ mode, want string }{{"updated", "old"}, {"recent", "recent"}, {"updated", "old"}} {
		page, err := app.ListProjectTopics(ProjectTopicPageRequest{
			Scope: "project", WorkspaceRoot: root, GroupFilter: "all", SortMode: tc.mode, Limit: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		app.ReleaseReadSnapshot(page.SnapshotID)
		if len(page.Items) != 1 || page.Items[0].Session == nil || page.Items[0].Session.SessionID != tc.want {
			t.Fatalf("mode=%s want=%s got=%+v", tc.mode, tc.want, page.Items)
		}
	}
}
