package session

import (
	"context"
	"fmt"

	"github.com/SivanCola/deepzora/internal/provider"
)

func materializeSnapshotMessages(ctx context.Context, history eventPageReader, accepted []Commit, acceptedSequence uint64) ([]provider.Message, error) {
	projection, _ := Project(nil)
	var cursor uint64
	if history != nil {
		for {
			startCursor := cursor
			page, err := history.Read(ctx, cursor, 1000)
			if err != nil {
				return nil, err
			}
			for _, commit := range page.Commits {
				if commit.LastSequence() > acceptedSequence {
					break
				}
				if commit.FirstSequence != cursor+1 {
					return nil, fmt.Errorf("%w: snapshot gap after %d", ErrDamagedStore, cursor)
				}
				if err := applyProjectionCommit(&projection, commit); err != nil {
					return nil, err
				}
				// Only UI messages are requested at this compatibility boundary.
				// Clearing the provider projection after each commit prevents a
				// second cumulative model-history allocation during reconstruction.
				projection.ModelMessages = nil
				cursor = commit.LastSequence()
			}
			if !page.Truncated || cursor >= acceptedSequence {
				break
			}
			if cursor <= startCursor {
				return nil, fmt.Errorf("%w: full snapshot cursor did not advance", ErrDamagedStore)
			}
		}
	}
	for _, commit := range accepted {
		if commit.LastSequence() <= cursor || commit.FirstSequence > acceptedSequence {
			continue
		}
		if commit.FirstSequence != cursor+1 {
			return nil, fmt.Errorf("%w: snapshot gap after %d", ErrDamagedStore, cursor)
		}
		if err := applyProjectionCommit(&projection, commit); err != nil {
			return nil, err
		}
		projection.ModelMessages = nil
		cursor = commit.LastSequence()
	}
	if cursor != acceptedSequence {
		return nil, fmt.Errorf("%w: read through %d, expected %d", ErrDamagedStore, cursor, acceptedSequence)
	}
	return projection.Messages, nil
}
