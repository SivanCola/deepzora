package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/SivanCola/deepzora/internal/attachment"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
)

func (p *FilesystemPersistence) rememberSessionObjects(ctx context.Context, dir, id string) error {
	path := filepath.Join(p.Root, ".content-v1")
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	digests := make(map[string]struct{})
	if err := p.visitSessionObjects(ctx, dir, id, func(digest string) { digests[digest] = struct{}{} }); err != nil {
		// A damaged target is still eligible for permanent removal. Keep the
		// verified prefix and independent recovery evidence. An incomplete
		// scan of a surviving session is never accepted by retirement.
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, ErrDamagedStore) {
			return err
		}
		root, openErr := os.OpenRoot(p.Root)
		if openErr != nil {
			return openErr
		}
		defer root.Close()
		if err = p.rememberRecentObjects(ctx, root, id); err != nil {
			return err
		}
	}
	return sessioncontent.New(path).RememberExisting(ctx, id, digests)
}

// Use the same framing and content resolver as archive export. A fork can
// inherit existing objects without publishing anything. Pre-existing stores
// also have no ownership markers, so a marker is never the only proof.
func (p *FilesystemPersistence) visitSessionObjects(ctx context.Context, dir, id string, visit func(string)) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("session: invalid content owner directory")
	}
	for _, name := range []string{"manifest.json", currentLogName} {
		st, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return ErrDamagedStore
		}
	}
	manifest, err := readStoredManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	if manifest.SessionID != id {
		return ErrStaleGeneration
	}
	if manifest.ContentRoot == ".content-v1" {
		return nil // a self-contained import
	}
	if manifest.ContentRoot != "" && manifest.ContentRoot != sharedContentRoot {
		return ErrUnsupportedVersion
	}
	log, err := os.Open(filepath.Join(dir, currentLogName))
	if err != nil {
		return err
	}
	defer log.Close()
	info, err = log.Stat()
	if err != nil {
		return err
	}
	contentRoot := p.Root
	borrowed := filepath.Dir(dir) == filepath.Join(p.Root, subagentCatalogDir)
	if borrowed {
		contentRoot = filepath.Dir(dir)
	}
	content := sessioncontent.New(filepath.Join(contentRoot, ".content-v1"))
	var recordErr error
	progress, err := scanHistoryLog(ctx, log, 0, 1, info.Size(), content, func(commit Commit) bool {
		for _, event := range commit.Events {
			if recordErr = visitEventContent(ctx, content, event, borrowed, visit); recordErr != nil {
				return false
			}
		}
		return true
	})
	if err != nil || recordErr != nil {
		return errors.Join(recordErr, err)
	}
	if progress.end != info.Size() {
		return ErrDamagedStore
	}
	refs, err := collectInboxContentRefsChecked(ctx, dir)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		visit(ref.Digest)
	}
	return nil
}

// History and recent-message materializations store the serialized message
// separately from its event envelope. Include every committed version, even
// when it is no longer visible in the latest projection.
func visitEventContent(ctx context.Context, store *sessioncontent.Store, event Event, borrowed bool, visit func(string)) error {
	payload := event.Payload
	if ref := event.PayloadRef; ref != nil {
		var err error
		payload, err = resolveContentPayload(ctx, store, *ref)
		if err != nil {
			return err
		}
		if !borrowed {
			visit(ref.Digest)
		}
	}
	track := func(data []byte) {
		sum := sha256.Sum256(data)
		visit(hex.EncodeToString(sum[:]))
	}
	messages, err := eventContentMessages(event, payload)
	if err != nil {
		return err
	}
	if !borrowed && event.Kind == "diagnostic" {
		var record struct {
			Type          string          `json:"type"`
			DisplayRecord json.RawMessage `json:"displayRecord"`
		}
		if json.Unmarshal(payload, &record) == nil && (record.Type == "display-notice-v1" || record.Type == "session-maintenance-v1") && len(record.DisplayRecord) > 0 {
			track(record.DisplayRecord)
		}
	}
	for _, message := range messages {
		for _, ref := range attachment.CollectContentRefs(message.ImageInputs) {
			visit(ref.Digest)
		}
		if borrowed || event.Kind == "model/context-replace" {
			continue
		}
		body, err := json.Marshal(message)
		if err != nil {
			return err
		}
		track(body)
	}
	return nil
}

// Only typed message attachments confer ownership. Diagnostics, tool data
// and other arbitrary JSON can also contain unrelated "digest" fields.
func eventContentMessages(event Event, payload json.RawMessage) ([]provider.Message, error) {
	switch event.Kind {
	case "message/complete", "message/upsert":
		var record struct {
			Message *provider.Message `json:"message"`
		}
		if err := strictPayload(payload, &record); err != nil || record.Message == nil {
			return nil, ErrDamagedStore
		}
		return []provider.Message{*record.Message}, nil
	case "history/replace":
		return replacementEventMessages(event, payload)
	case "model/context-replace":
		if bytes.Contains(payload, []byte(`"image_inputs"`)) {
			return decodeReplacementMessages(event, payload)
		}
	}
	return nil, nil
}

func retainEventImages(ctx context.Context, store *sessioncontent.Store, event Event) error {
	if store == nil || !bytes.Contains(event.Payload, []byte(`"image_inputs"`)) {
		return nil
	}
	messages, err := eventContentMessages(event, event.Payload)
	if err != nil {
		return err
	}
	for _, msg := range messages {
		for _, ref := range attachment.CollectContentRefs(msg.ImageInputs) {
			if err := store.Retain(ctx, ref); err != nil {
				// A child uses its host controller's resolver. Its own log
				// can therefore reference an original in the parent catalog.
				if errors.Is(err, os.ErrNotExist) && filepath.Base(filepath.Dir(store.Root())) == subagentCatalogDir {
					continue
				}
				return err
			}
		}
	}
	return nil
}
