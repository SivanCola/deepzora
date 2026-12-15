package session

import (
	"context"
	"path/filepath"
)

// SummaryGeneration is for frozen display lists. It reuses an observed storage
// identity only while both the identity file and the session sources are
// unchanged. Content reads and writer admission still use StorageGeneration.
func (q *Query) SummaryGeneration(ctx context.Context, ref SessionRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if q == nil {
		return q.StorageGeneration(ctx, ref)
	}
	if err := ref.validate(q.hostID); err != nil {
		return "", err
	}
	fs, ok := q.persistence.(*FilesystemPersistence)
	if !ok {
		return q.StorageGeneration(ctx, ref)
	}
	entry := fs.metadataReads.get(ref.SessionID)
	if entry == nil || !entry.revision.current(fs.Root) {
		return q.StorageGeneration(ctx, ref)
	}
	path := filepath.Join(entry.revision.paths[summaryDirectory], storageIdentityName)
	stamp, stable := readSummaryVersion(path, summaryIdentity)
	if stable && entry.generation != "" && stamp == entry.identity {
		return entry.generation, ctx.Err()
	}
	generation, err := q.StorageGeneration(ctx, ref)
	if err != nil || !stable {
		return generation, err
	}
	if after, ok := readSummaryVersion(path, summaryIdentity); ok && after == stamp && entry.revision.current(fs.Root) {
		fs.metadataReads.bindGeneration(ref.SessionID, entry, stamp, generation)
	}
	return generation, nil
}

func (c *sessionMetadataReads) bindGeneration(id string, entry *sessionMetadataRead, stamp summaryFileVersion, generation string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[id]; element != nil && element.Value == entry {
		updated := *entry
		updated.identity, updated.generation = stamp, generation
		element.Value = &updated
	}
}
