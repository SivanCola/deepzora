package teamroster

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SivanCola/deepzora/internal/secrets"
	"path/filepath"
	"regexp"
	"time"
	"unicode/utf8"
)

// A group's log and round state live in groups/<id>/ under the store.
const (
	groupsDir    = "groups"
	GroupLogFile = "log.jsonl"
	RoundFile    = "round.json"
)

var lineCode = regexp.MustCompile(`^[a-z0-9_.]{0,64}$`)

// MaxLineRunes bounds the text one group line keeps; the speaker's own session
// holds the whole reply.
const MaxLineRunes = 20000

// LineKind tells a message from something the host observed.
type LineKind string

const (
	LinePost  LineKind = "post"
	LineEvent LineKind = "event"
)

// EventKind is what the host observed about a member or the round.
type EventKind string

const (
	EventPassed   EventKind = "passed"
	EventMissed   EventKind = "missed"
	EventWorking  EventKind = "working"
	EventFinished EventKind = "finished"
	EventFailed   EventKind = "failed"
	EventPaused   EventKind = "paused"
	EventResumed  EventKind = "resumed"
	EventStopped  EventKind = "stopped"
	EventCut      EventKind = "cut"
	EventMemory   EventKind = "memory"
)

func (k EventKind) valid() bool {
	switch k {
	case EventPassed, EventMissed, EventWorking, EventFinished, EventFailed,
		EventPaused, EventResumed, EventStopped, EventCut, EventMemory:
		return true
	}
	return false
}

// GroupLine is one entry of a group's log. A post is a member's or the user's
// message; an event names the member it is about in From, or the user for the
// round itself, and Code says why when the host knows. Length is the rune count
// of a post's text before it was cut to MaxLineRunes, 0 when whole.
type GroupLine struct {
	Seq           int64     `json:"seq"`
	At            time.Time `json:"at"`
	From          string    `json:"from"`
	Kind          LineKind  `json:"kind"`
	Text          string    `json:"text,omitempty"`
	Length        int       `json:"length,omitempty"`
	Mentions      []string  `json:"mentions,omitempty"`
	Everyone      bool      `json:"everyone,omitempty"`
	Event         EventKind `json:"event,omitempty"`
	Count         int       `json:"count,omitempty"`
	Code          string    `json:"code,omitempty"`
	Late          bool      `json:"late,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	RequestDigest string    `json:"requestDigest,omitempty"`
	Source        string    `json:"source,omitempty"`
}

func (l *GroupLine) check() error {
	if l.Source != "" && l.Source != "scheduler" {
		return fieldErr("line.source", ErrInvalid)
	}
	if l.From != ByUser && !agentID.MatchString(l.From) {
		return fieldErr("line.from", ErrInvalid)
	}
	for _, m := range l.Mentions {
		if !agentID.MatchString(m) {
			return fieldErr("mentions", ErrInvalid)
		}
	}
	if !lineCode.MatchString(l.Code) {
		return fieldErr("line.code", ErrInvalid)
	}
	switch l.Kind {
	case LinePost:
		if l.Event != "" || l.Code != "" {
			return fieldErr("line.event", ErrInvalid)
		}
	case LineEvent:
		if !l.Event.valid() {
			return fieldErr("line.event", ErrInvalid)
		}
	default:
		return fieldErr("line.kind", ErrInvalid)
	}
	return nil
}

func (s Store) groupDir(group string) (string, error) {
	if s.Dir == "" {
		return "", errNoDir
	}
	if !groupID.MatchString(group) {
		return "", fieldErr("group.id", ErrInvalid)
	}
	return filepath.Join(s.Dir, groupsDir, group), nil
}

// AppendLine adds l under the next sequence number, or returns the stored line
// for a repeated RequestID, and stamps At when zero.
func (s Store) AppendLine(ctx context.Context, group string, l GroupLine) (GroupLine, error) {
	line, _, err := s.AppendLineOnce(ctx, group, l)
	return line, err
}

// AppendLineOnce adds l unless its request ID already exists, reporting
// whether this call created the stored line. A conflicting digest is rejected.
func (s Store) AppendLineOnce(ctx context.Context, group string, l GroupLine) (GroupLine, bool, error) {
	l.Text = secrets.MaskerFor(secrets.PolicyFromContext(ctx)).String(l.Text)
	if err := l.check(); err != nil {
		return GroupLine{}, false, err
	}
	dir, err := s.groupDir(group)
	if err != nil {
		return GroupLine{}, false, err
	}
	if n := utf8.RuneCountInString(l.Text); n > MaxLineRunes {
		l.Text, l.Length = string([]rune(l.Text)[:MaxLineRunes]), n
	}
	created := false
	err = s.withLock(ctx, dir, GroupLogFile, func() error {
		path := filepath.Join(dir, GroupLogFile)
		// Invalid UTF-8 is normalized by JSON. Rebuild from the resulting
		// records so the digest agrees with older readers after a restart.
		if len(l.RequestID) > groupIndexMaxRequestBytes || !utf8.ValidString(l.Text) ||
			!utf8.ValidString(l.RequestID) || !utf8.ValidString(l.RequestDigest) {
			var legacyErr error
			created, legacyErr = appendLegacyGroupLine(path, &l)
			return legacyErr
		}
		index, loadErr := s.loadGroupLogIndexLocked(group, dir, path)
		if errors.Is(loadErr, errGroupLogNotIndexable) {
			var legacyErr error
			created, legacyErr = appendLegacyGroupLine(path, &l)
			return legacyErr
		}
		if loadErr != nil {
			return loadErr
		}
		var appendErr error
		created, appendErr = appendIndexedGroupLine(dir, path, index, &l)
		return appendErr
	})
	if err != nil {
		return GroupLine{}, false, err
	}
	return l, created, nil
}

func appendLegacyGroupLine(path string, line *GroupLine) (bool, error) {
	var last int64
	var existing *GroupLine
	if err := readLines(path, func(old GroupLine) {
		last = old.Seq
		if line.RequestID != "" && old.RequestID == line.RequestID {
			copy := old
			existing = &copy
		}
	}); err != nil {
		return false, err
	}
	if existing != nil {
		if existing.RequestDigest != line.RequestDigest {
			return false, ErrRequestReused
		}
		*line = *existing
		return false, nil
	}
	line.Seq = last + 1
	if line.At.IsZero() {
		line.At = time.Now().UTC()
	}
	return true, appendJSONL(path, *line)
}

// Lines returns up to limit lines after sequence number after, oldest first;
// limit 0 or less is every one of them.
func (s Store) Lines(group string, after int64, limit int) ([]GroupLine, error) {
	return s.groupLinesWindow(group, true, after, -1, limit)
}

// LinesBefore returns the last limit lines before sequence number before (0 is
// the end of the log), oldest first, for paging back through it.
func (s Store) LinesBefore(group string, before int64, limit int) ([]GroupLine, error) {
	return s.groupLinesWindow(group, false, before, -1, limit)
}

// ScanLines streams persisted group events without retaining the transcript.
func (s Store) ScanLines(group string, visit func(GroupLine)) error {
	dir, err := s.groupDir(group)
	if err != nil {
		return err
	}
	return readLines(filepath.Join(dir, GroupLogFile), visit)
}

func (s Store) GroupLogPath(group string) (string, error) {
	dir, err := s.groupDir(group)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GroupLogFile), nil
}

func readLines(path string, fn func(GroupLine)) error {
	return readJSONL(path, func(line []byte) error {
		var l GroupLine
		if err := json.Unmarshal(line, &l); err != nil {
			return err
		}
		fn(l)
		return nil
	})
}
