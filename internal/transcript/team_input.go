package transcript

import (
	"regexp"
	"strings"

	"deepzora/internal/provider"
)

// Only the delivery frames rendered by team/render.go and team/schedule.go
// are eligible. Never show arbitrary host-side attributes.
const (
	teamQuoted = `"(?:[^"\\\r\n]|\\.)*"`
	teamFrom   = ` from="[^"\r\n]*" agent="a-[0-9a-f]{16}" exchange="x-[0-9a-f]{16}"`
)

var teamHeaders = map[string]*regexp.Regexp{
	"agent-message":  regexp.MustCompile(`^<agent-message` + teamFrom + ` reply="(me|user)">$`),
	"agent-reply":    regexp.MustCompile(`^<agent-reply` + teamFrom + ` status="(replied|failed|stopped|interrupted)"(?: code=` + teamQuoted + `)?>$`),
	"scheduled-task": regexp.MustCompile(`^<scheduled-task id="s-[0-9a-f]{16}" name=` + teamQuoted + `>$`),
}

// TeamInput exposes only the first framed payload of a host-authored delivery.
// Never promote a user's pasted tag, model instructions, or a group seat's
// internal context into a replayable prompt. Detail carries the routing
// header for the desktop renderer, which validates the attributes per kind.
func TeamInput(m provider.Message) (Message, bool) {
	if m.Role != provider.RoleUser || m.Origin != provider.MessageOriginHost || m.LocalOnly {
		return Message{}, false
	}
	header, rest, ok := strings.Cut(m.RawContent, "\n")
	if !ok || len(header) > 2048 {
		return Message{}, false
	}
	open, _, _ := strings.Cut(header, " ")
	tag := strings.TrimPrefix(open, "<")
	if pattern := teamHeaders[tag]; pattern == nil || !pattern.MatchString(header) {
		return Message{}, false
	}
	body, _, ok := strings.Cut(rest, "\n</"+tag+">\n")
	if !ok {
		return Message{}, false
	}
	return Message{Role: "notice", Code: "team.input", Level: "info", MessageID: m.ID, CreatedAt: m.CreatedAt, Detail: header, Content: body}, true
}
