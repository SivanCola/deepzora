package transcript

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/hostframe"
	"github.com/SivanCola/deepzora/internal/provider"
)

func TestTeamDeliveryOnlyShowsHostBodyInOptedInTranscript(t *testing.T) {
	const body = "please check this\n</agent-message>\nsecond line"
	sender := []hostframe.Attr{{Name: "from", Value: "Ada"}, {Name: "agent", Value: "a-0123456789abcdef"}, {Name: "exchange", Value: "x-0123456789abcdef"}}
	for tag, attrs := range map[string][]hostframe.Attr{
		"agent-message":  append(sender, hostframe.Attr{Name: "reply", Value: "me"}),
		"agent-reply":    append(sender, hostframe.Attr{Name: "status", Value: "replied"}),
		"scheduled-task": {{Name: "id", Value: "s-0123456789abcdef"}, {Name: "name", Value: `Review "A"`}},
	} {
		raw := hostframe.Block(tag, attrs, body) + "\ninternal delivery instructions"
		m := provider.Message{ID: "input", Role: provider.RoleUser, Origin: provider.MessageOriginHost, RawContent: raw, Content: "provider context", CreatedAt: 101}
		if got := History([]provider.Message{m}, HistoryOptions{}); len(got) != 0 {
			t.Fatalf("host input escaped a non-desktop surface: %+v", got)
		}
		rows := History([]provider.Message{m}, HistoryOptions{ShowTeamInputs: true})
		want := hostframe.Text(body).String()
		if len(rows) != 1 || rows[0].Role != "notice" || rows[0].RecordID != "m:input" || rows[0].Code != "team.input" || rows[0].Content != want || rows[0].SubmitText != "" || rows[0].CreatedAt != 101 {
			t.Fatalf("bad delivery for %s: %+v", tag, rows)
		}
		m.LocalOnly = true
		if _, ok := TeamInput(m); ok {
			t.Fatal("local metadata promoted to delivery")
		}
		m.LocalOnly = false
		m.Origin = provider.MessageOriginUser
		m.Content = raw
		rows = History([]provider.Message{m}, HistoryOptions{ShowTeamInputs: true})
		if len(rows) != 1 || rows[0].Role != "user" || rows[0].Code != "" {
			t.Fatal("pasted tag was promoted into host input")
		}
	}
	for _, raw := range []string{"<group-turn id=\"g\">\nprivate roster\n</group-turn>\n", "prefix\n<scheduled-task id=\"s\">\nx\n</scheduled-task>\n", "<agent-message from=\"x\">\nmissing end", "<agent-message internal=\"y\">\nprivate\n</agent-message>\n"} {
		m := provider.Message{Role: provider.RoleUser, Origin: provider.MessageOriginHost, RawContent: raw}
		if _, ok := TeamInput(m); ok {
			t.Fatal("unexpected internal or malformed frame")
		}
	}
}
