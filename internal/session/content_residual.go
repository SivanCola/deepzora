package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/SivanCola/deepzora/internal/attachment"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
)

// A receipt for an older purge can outlive its event log. Recover only exact
// message bodies from that session's private snapshots. Never infer ownership
// from the age, name or lack of a reference to an arbitrary shared object.
func (p *FilesystemPersistence) rememberRecentObjects(ctx context.Context, root *os.Root, id string) error {
	for _, dir := range []string{".content-v1", recoveryCacheName, filepath.Join(recoveryCacheName, id)} {
		info, err := root.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("session: unsafe recovery directory")
		}
	}
	cache, err := root.OpenRoot(filepath.Join(recoveryCacheName, id))
	if err != nil {
		return err
	}
	defer cache.Close()
	objects := sessioncontent.New(filepath.Join(p.Root, ".content-v1"))
	claims := map[string]struct{}{}
	snapshot := residualSnapshot(cache, id)
	for _, entry := range snapshot.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		body := entry.Inline
		if ref := entry.ContentRef; ref != nil {
			// An external entry's inline text is a preview, not the full original.
			if ref.Bytes > secretHistoryProjectionBudget {
				continue
			}
			f, err := objects.Open(ctx, *ref)
			if err != nil {
				continue
			}
			body, err = io.ReadAll(io.LimitReader(f, ref.Bytes))
			if closeErr := f.Close(); err != nil || closeErr != nil {
				return errors.Join(err, closeErr)
			}
		}
		var msg provider.Message
		if json.Unmarshal(body, &msg) == nil && msg.ID == entry.MessageID && string(msg.Role) == entry.Role {
			rememberMessageBytes(msg, body, claims)
		}
	}
	// The previous checkpoint can contain a superseded message. A checkpoint
	// can also be the sole survivor after a crash while writing recent-v1.json.
	for _, checkpoint := range residualCheckpoints(cache) {
		if checkpoint.SessionID != id || checkpoint.Version != recoveryFormatVersion || checkpoint.StorageGeneration == "" ||
			snapshot.StorageGeneration != "" && checkpoint.StorageGeneration != snapshot.StorageGeneration || len(checkpoint.RecentMessages) > RecentMessageLimit {
			continue
		}
		for _, msg := range checkpoint.RecentMessages {
			if err := ctx.Err(); err != nil {
				return err
			}
			if body, err := json.Marshal(msg); err == nil {
				rememberMessageBytes(msg, body, claims)
			}
		}
	}
	return objects.RememberExisting(ctx, id, claims)
}

func residualSnapshot(dir *os.Root, id string) RecentSnapshot {
	info, err := dir.Lstat(recentSnapshotName)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return RecentSnapshot{}
	}
	body, err := dir.ReadFile(recentSnapshotName)
	var snapshot RecentSnapshot
	if err != nil || json.Unmarshal(body, &snapshot) != nil || snapshot.Version != recoveryFormatVersion || snapshot.SessionID != id ||
		snapshot.StorageGeneration == "" || len(snapshot.Entries) > RecentMessageLimit {
		return RecentSnapshot{}
	}
	return snapshot
}

// Never open the repair path here: it creates and rotates caches. An invalid
// projection cannot provide additional evidence for deleting shared objects.
func residualCheckpoints(dir *os.Root) []recoveryCheckpoint {
	info, err := dir.Lstat(recoveryDBName)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil
	}
	db, err := bolt.Open(recoveryDBName, 0600, &bolt.Options{
		ReadOnly: true, Timeout: 100 * time.Millisecond, OpenFile: dir.OpenFile,
	})
	if err != nil {
		return nil
	}
	defer db.Close()
	checkpoints, _ := (&recoveryStore{db: db}).loadCheckpoints()
	return checkpoints
}

func rememberMessageBytes(msg provider.Message, body []byte, claims map[string]struct{}) {
	if msg.ID == "" || msg.Role == "" {
		return
	}
	hash := sha256.Sum256(body)
	claims[hex.EncodeToString(hash[:])] = struct{}{}
	envelope := sha256.New()
	_, _ = io.WriteString(envelope, `{"message":`)
	_, _ = envelope.Write(body)
	_, _ = io.WriteString(envelope, "}")
	claims[hex.EncodeToString(envelope.Sum(nil))] = struct{}{}
	for _, ref := range attachment.CollectContentRefs(msg.ImageInputs) {
		claims[ref.Digest] = struct{}{}
	}
}
