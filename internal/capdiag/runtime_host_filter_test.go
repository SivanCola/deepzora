package capdiag

import (
	"errors"
	"testing"

	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestMergeRuntimeHostHonorsServerFilter(t *testing.T) {
	host := plugin.NewHostWithProfile(plugin.HostProfileCore)
	host.RecordFailure(plugin.Spec{Name: "allowed"}, errors.New("allowed failed"))
	host.RecordFailure(plugin.Spec{Name: "denied"}, errors.New("denied failed"))
	var rep MCPReport
	var issues []Issue
	mergeRuntimeHost(&rep, host, "", "", "", &issues, func(name string) bool { return name == "allowed" })
	if len(issues) != 1 || issues[0].Name != "allowed" {
		t.Fatalf("filtered failure issues = %+v, want only allowed", issues)
	}
	for _, issue := range issues {
		if issue.Name == "denied" {
			t.Fatalf("denied server leaked into diagnostics issues: %+v", issue)
		}
	}
	var repAll MCPReport
	var issuesAll []Issue
	mergeRuntimeHost(&repAll, host, "", "", "", &issuesAll, nil)
	if len(issuesAll) != 2 {
		t.Fatalf("unfiltered failure issues = %+v, want both", issuesAll)
	}
}
