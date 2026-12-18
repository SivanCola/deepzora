package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/SivanCola/deepzora/internal/provider"
)

type composerBaselineState struct {
	valid      bool
	generation string
	version    uint64
	sequence   uint64
	digest     string
}

// composerBaselineRuntime lives only as long as its owning Session.
type composerBaselineRuntime struct {
	version uint64
	memo    composerBaselineState
}

// noteComposerBaseline runs under Session.mu during commit acceptance.
func (s *Session) noteComposerBaseline(commit Commit) {
	if commitAffectsComposerBaseline(commit) {
		s.composerBaselineCache.version++
	}
}

// ComposerBaseline returns the digest of the user-visible history that a
// Desktop draft was based on. Live runtimes keep a generation- and
// revision-checked digest for the lifetime of the Session; cold reads keep the
// existing full-snapshot path because they have no runtime instance to bind a
// cache to.
func (q *Query) ComposerBaseline(ctx context.Context, ref SessionRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if q == nil || q.persistence == nil {
		return "", fmt.Errorf("session: nil session query")
	}
	if err := ref.validate(q.hostID); err != nil {
		return "", err
	}
	if q.service != nil {
		if runtime, ok := q.service.Runtime(ref); ok {
			return runtime.Session().composerBaseline(ctx)
		}
	}
	snapshot, err := q.coldSnapshot(ctx, ref)
	if err != nil {
		return "", err
	}
	return composerBaselineDigest(snapshot.Projection)
}

func composerBaselineDigest(projection Projection) (string, error) {
	keys := make([]string, 0, len(projection.Submissions.byID))
	for key := range projection.Submissions.byID {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	users := make([]json.RawMessage, 0)
	for _, message := range projection.Messages {
		if message.Role != provider.RoleUser {
			continue
		}
		encoded, err := json.Marshal(message)
		if err != nil {
			return "", err
		}
		users = append(users, encoded)
	}
	encoded, err := json.Marshal(struct {
		Receipts []string
		Users    []json.RawMessage
	}{keys, users})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded)), nil
}

func (s *Session) composerBaseline(ctx context.Context) (string, error) {
	for range 4 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// Capture the immutable submission index and the exact accepted prefix together.
		// A best-effort Snapshot can omit durable messages on I/O errors.
		s.mu.Lock()
		generation, sequence := s.storageGeneration, s.next-1
		cache := &s.composerBaselineCache
		version := cache.version
		if generation != "" && cache.memo.valid && cache.memo.generation == generation && cache.memo.version == version {
			cache.memo.sequence = sequence
			digest := cache.memo.digest
			s.mu.Unlock()
			return digest, nil
		}
		projection := Projection{Submissions: s.projection.Submissions}
		external := s.externalHistory
		var tail []Commit
		history := s.coldHandle
		if external {
			if s.binding != nil {
				history = s.binding.handle
			}
			tail = cloneCommits(s.commits)
		} else {
			projection.Messages = append([]provider.Message(nil), s.projection.Messages...)
		}
		s.mu.Unlock()

		if external {
			messages, err := materializeSnapshotMessages(ctx, history, tail, sequence)
			if err != nil {
				return "", err
			}
			projection.Messages = messages
		}
		digest, err := composerBaselineDigest(projection)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		s.mu.Lock()
		if s.storageGeneration != generation || cache.version != version {
			s.mu.Unlock()
			continue
		}
		if generation != "" {
			cache.memo = composerBaselineState{valid: true, generation: generation, version: version, sequence: sequence, digest: digest}
		}
		s.mu.Unlock()
		return digest, nil
	}
	return "", fmt.Errorf("session: history changed while checking the draft")
}

// commitAffectsComposerBaseline identifies commits that can change either the
// ordered user messages or the set of accepted submission identities. Assistant
// output, model settings and stream checkpoints leave the draft baseline alone.
func commitAffectsComposerBaseline(commit Commit) bool {
	for _, event := range commit.Events {
		switch event.Kind {
		case "message/complete":
			var body struct {
				Message *struct {
					Role provider.Role `json:"role"`
				} `json:"message"`
			}
			if json.Unmarshal(event.Payload, &body) != nil || body.Message == nil || body.Message.Role == provider.RoleUser {
				return true
			}
		case "message/upsert", "message/retract", "history/replace", "submission/accepted":
			return true
		}
	}
	return false
}
