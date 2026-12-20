package session

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/historywork"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
)

// Query is the read model shared by desktop, CLI, Serve, ACP and bots. It uses
// an attached runtime when one exists and otherwise opens only a read handle;
// querying cold history never constructs an Agent or acquires writer ownership.
type Query struct {
	maintenance          *historywork.Coordinator
	readMu               sync.Mutex
	readScopes           map[string]*queryReadScope
	metadataOnlyListings bool
	hostID               string
	persistence          SessionPersistence
	service              *Service
	rebuildMu            sync.Mutex
	rebuilding           map[string]struct{}
	metadataQueue        []metadataRebuildTask
	metadataWorkers      int
	metadataFailures     map[string]error
	catalogObserved      map[string]catalogObservation
	catalogRevision      uint64
	catalogPublication   uint64
	catalogPublished     map[string]uint64
	catalogChanges       chan struct{}
	generation           map[string]uint64
	rebuildCtx           context.Context
	rebuildStop          context.CancelFunc
	rebuildWG            sync.WaitGroup
	closed               bool
	slots                *rebuildSlots
	indexMu              sync.Mutex
	indexLocks           map[string]*sync.Mutex
	contentMu            sync.Mutex
	contentGrants        map[string]time.Time
	searchMu             sync.Mutex
	searchBuilds         map[string]*searchPreparation
	historyMu            sync.Mutex
	historyBuilds        map[string]*historyPreparation
}

func (s *Service) Query() *Query {
	if s == nil {
		return nil
	}
	return s.query
}

// HostID is the namespace for references built from registered workspace IDs.
func (q *Query) HostID() string {
	if q == nil {
		return ""
	}
	return q.hostID
}

// StorageRoot identifies this query's durable catalog for disposable host
// indexes. Callers must still resolve sessions through Query rather than read
// files underneath this directory themselves.
func (q *Query) StorageRoot() string {
	if q == nil {
		return ""
	}
	if filesystem, ok := q.persistence.(*FilesystemPersistence); ok {
		return filesystem.Root
	}
	return ""
}

func newQuery(hostID string, persistence SessionPersistence, service *Service) *Query {
	rebuildCtx, rebuildStop := context.WithCancel(context.Background())
	query := &Query{
		hostID: hostID, persistence: persistence, service: service,
		rebuilding: map[string]struct{}{}, generation: map[string]uint64{}, rebuildCtx: rebuildCtx,
		metadataFailures: map[string]error{},
		catalogObserved:  map[string]catalogObservation{}, catalogChanges: make(chan struct{}, 1),
		catalogPublished: map[string]uint64{},
		rebuildStop:      rebuildStop, slots: newRebuildSlots(2),
		indexLocks:    map[string]*sync.Mutex{},
		contentGrants: map[string]time.Time{},
		searchBuilds:  map[string]*searchPreparation{},
		historyBuilds: map[string]*historyPreparation{},
	}
	return query
}

func contentGrantKey(sessionID, storageGeneration, digest string, bytes int64, indexDigest string) string {
	return sessionID + "\x00" + storageGeneration + "\x00" + digest + "\x00" + fmt.Sprint(bytes) + "\x00" + indexDigest
}

func (q *Query) storageGeneration(sessionID string) string {
	filesystem, ok := q.persistence.(*FilesystemPersistence)
	if !ok {
		return ""
	}
	dir, err := filesystem.sessionDir(sessionID, true)
	if err != nil {
		return ""
	}
	manifest, err := readStoredManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return ""
	}
	identity, err := readStorageIdentity(dir, manifest)
	if err != nil {
		return ""
	}
	return identity.Generation
}

func (q *Query) authorizeContentForGeneration(sessionID, generation, digest string, bytes int64, indexDigest string) {
	if generation == "" {
		return
	}
	q.contentMu.Lock()
	defer q.contentMu.Unlock()
	now := time.Now()
	for key, expiry := range q.contentGrants {
		if !expiry.After(now) {
			delete(q.contentGrants, key)
		}
	}
	q.contentGrants[contentGrantKey(sessionID, generation, digest, bytes, indexDigest)] = now.Add(15 * time.Minute)
}

func (q *Query) contentAuthorized(sessionID, digest string, bytes int64, indexDigest string) bool {
	generation := q.storageGeneration(sessionID)
	if generation == "" {
		return false
	}
	q.contentMu.Lock()
	defer q.contentMu.Unlock()
	key := contentGrantKey(sessionID, generation, digest, bytes, indexDigest)
	expiry, ok := q.contentGrants[key]
	if !ok || !expiry.After(time.Now()) {
		delete(q.contentGrants, key)
		return false
	}
	return true
}

func (q *Query) projectionLock(kind, sessionID string) *sync.Mutex {
	key := kind + "\x00" + sessionID
	q.indexMu.Lock()
	defer q.indexMu.Unlock()
	lock := q.indexLocks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		q.indexLocks[key] = lock
	}
	return lock
}

// Close stops catalog work owned by this query. Individual List callers do not
// own shared rebuilds, so cancelling one request never cancels work another
// caller may use; the host query lifetime is the cancellation boundary.
func (q *Query) Close() {
	if q == nil {
		return
	}
	q.rebuildMu.Lock()
	if !q.closed {
		q.closed = true
		if q.rebuildStop != nil {
			q.rebuildStop()
		}
	}
	q.rebuildMu.Unlock()
	q.rebuildWG.Wait()
}

func (q *Query) Snapshot(ctx context.Context, ref SessionRef) (Snapshot, error) {
	if q == nil || q.persistence == nil {
		return Snapshot{}, fmt.Errorf("session: nil session query")
	}
	if err := ref.validate(q.hostID); err != nil {
		return Snapshot{}, err
	}
	if q.service != nil {
		if runtime, ok := q.service.Runtime(ref); ok {
			return runtime.Session().Snapshot(), nil
		}
	}
	return q.coldSnapshot(ctx, ref)
}

func (q *Query) coldSnapshot(ctx context.Context, ref SessionRef) (Snapshot, error) {
	handle, err := q.persistence.Open(ref.SessionID, ReadOnly)
	if err != nil {
		return Snapshot{}, err
	}
	defer handle.Close(context.WithoutCancel(ctx))
	projection := Projection{}
	var cursor uint64
	for {
		page, readErr := handle.Read(ctx, cursor, 1000)
		if readErr != nil {
			return Snapshot{}, readErr
		}
		for _, commit := range page.Commits {
			if err := applyProjectionCommit(&projection, commit); err != nil {
				return Snapshot{}, err
			}
		}
		if !page.Truncated {
			break
		}
		if page.Next <= cursor {
			return Snapshot{}, fmt.Errorf("%w: cold history cursor did not advance", ErrDamagedStore)
		}
		cursor = page.Next
	}
	sequence := projection.CommittedSequence
	return Snapshot{EventSequence: sequence, DurableSequence: sequence, PersistenceStatus: PersistenceReady, Projection: projection}, nil
}

func (q *Query) History(ctx context.Context, ref SessionRef) ([]provider.Message, error) {
	snapshot, err := q.Snapshot(ctx, ref)
	if err != nil {
		return nil, err
	}
	return provider.MaskMessagesWithPolicy(append([]provider.Message(nil), snapshot.Projection.Messages...), provider.SignedProjection{}, secrets.PolicyFromContext(ctx)), nil
}

// Stat returns one header-backed metadata observation without opening event
// bodies. Live projection state overlays the disposable cache, matching List.
func (q *Query) Stat(ctx context.Context, ref SessionRef) (SessionInfo, error) {
	return q.readInfo(ctx, ref, false)
}

// Summary is a display-only lookup for a catalog member. File-backed stores
// can reuse an unchanged summary. Execution and ownership checks still use
// Stat, which verifies metadata bytes on every call.
func (q *Query) Summary(ctx context.Context, ref SessionRef) (SessionInfo, error) {
	return q.readInfo(ctx, ref, true)
}

func (q *Query) readInfo(ctx context.Context, ref SessionRef, summary bool) (SessionInfo, error) {
	if q == nil || q.persistence == nil {
		return SessionInfo{}, fmt.Errorf("session: nil session query")
	}
	if err := ref.validate(q.hostID); err != nil {
		return SessionInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return SessionInfo{}, err
	}
	read := q.persistence.Stat
	if summary {
		if index, ok := q.persistence.(interface {
			summary(context.Context, string) (SessionInfo, error)
		}); ok {
			read = index.summary
		}
	}
	publication := q.catalogReadPublication()
	info, err := read(ctx, ref.SessionID)
	if err != nil {
		return SessionInfo{}, err
	}
	q.enrichInfo(&info, publication)
	return info, nil
}

// ResolveSessionID turns a caller-selected opaque ID into a server-observed
// SessionRef. The requested value is used only for equality; every identity
// returned to filesystem-backed readers comes from the persistence catalog.
func (q *Query) ResolveSessionID(ctx context.Context, requested string) (SessionRef, error) {
	if q == nil || q.persistence == nil {
		return SessionRef{}, fmt.Errorf("session: nil session query")
	}
	candidate := strings.TrimSpace(requested)
	if err := validateSessionID(candidate); err != nil {
		return SessionRef{}, err
	}
	cursor := ""
	for {
		page, err := q.persistence.List(ctx, cursor, 100)
		if err != nil {
			return SessionRef{}, err
		}
		for _, info := range page.Sessions {
			if info.SessionID == candidate {
				return SessionRef{HostID: q.hostID, SessionID: info.SessionID}, nil
			}
		}
		if page.NextCursor == "" {
			return SessionRef{}, fmt.Errorf("%w: %s", ErrSessionNotFound, candidate)
		}
		if page.NextCursor <= cursor {
			return SessionRef{}, fmt.Errorf("%w: catalog cursor did not advance", ErrDamagedStore)
		}
		cursor = page.NextCursor
	}
}

// ParentSessionID resolves a catalog-observed identity before reading its
// immutable lineage. Agent subtask ownership depends on this narrow reader,
// without depending on a concrete persistence implementation.
func (q *Query) ParentSessionID(ctx context.Context, id string) (string, error) {
	ref, err := q.ResolveSessionID(ctx, id)
	if err != nil {
		return "", err
	}
	info, err := q.Stat(ctx, ref)
	return info.ParentSessionID, err
}

func (q *Query) List(ctx context.Context, cursor string, limit int) (SessionPage, error) {
	if q == nil || q.persistence == nil {
		return SessionPage{}, fmt.Errorf("session: nil session query")
	}
	publication := q.catalogReadPublication()
	page, err := q.persistence.List(ctx, cursor, limit)
	if err != nil {
		return SessionPage{}, err
	}
	for i := range page.Sessions {
		q.enrichInfo(&page.Sessions[i], publication)
	}
	return page, nil
}

func (q *Query) enrichInfo(info *SessionInfo, publication uint64) {
	info.Ref = SessionRef{HostID: q.hostID, SessionID: info.SessionID}
	if info.Error != "" {
		q.observeCatalogInfo(*info, publication)
		return
	}
	if q.service != nil {
		if runtime, ok := q.service.Runtime(info.Ref); ok {
			applyCatalogMetadata(info, runtime.Session().CatalogMetadata())
			q.observeCatalogInfo(*info, publication)
			return
		}
	}
	if !q.metadataOnlyListings && IsFramedCodec(info.Codec) && info.MetadataStatus != MetadataReady {
		q.rebuildMu.Lock()
		failure := q.metadataFailures[info.SessionID]
		q.rebuildMu.Unlock()
		if failure != nil {
			info.MetadataStatus, info.Error = MetadataFailed, failure.Error()
			q.observeCatalogInfo(*info, publication)
			return
		}
		q.observeCatalogInfo(*info, publication)
		q.scheduleMetadataRebuild(info.SessionID)
		return
	}
	q.observeCatalogInfo(*info, publication)
}

func applyCatalogMetadata(info *SessionInfo, metadata catalogMetadata) {
	info.Title, info.TitleSequence = metadata.Title, metadata.TitleSequence
	info.ModelRef, info.ModelIdentity = metadata.ModelRef, metadata.ModelIdentity
	info.Turns, info.Preview, info.MetadataStatus = metadata.Turns, metadata.Preview, MetadataReady
	info.EventSequence, info.ResultSequence = metadata.Sequence, metadata.ResultSequence
}

func (q *Query) scheduleMetadataRebuild(sessionID string) {
	if _, ok := q.persistence.(*FilesystemPersistence); !ok {
		return
	}
	q.rebuildMu.Lock()
	if q.closed {
		q.rebuildMu.Unlock()
		return
	}
	if _, exists := q.rebuilding[sessionID]; exists {
		q.rebuildMu.Unlock()
		return
	}
	q.rebuilding[sessionID] = struct{}{}
	delete(q.metadataFailures, sessionID)
	generation := q.generation[sessionID]
	q.metadataQueue = append(q.metadataQueue, metadataRebuildTask{sessionID, generation})
	if q.metadataWorkers < 2 {
		q.metadataWorkers++
		q.rebuildWG.Add(1)
		go q.runMetadataRebuilds()
	}
	q.rebuildMu.Unlock()
}

type metadataRebuildTask struct {
	sessionID  string
	generation uint64
}

// Keep a deduplicated ID queue, not one goroutine per session. Workers wait
// behind user history/recovery work and continue without another List call.
func (q *Query) runMetadataRebuilds() {
	defer q.rebuildWG.Done()
	for {
		q.rebuildMu.Lock()
		if q.closed || len(q.metadataQueue) == 0 {
			q.metadataWorkers--
			if q.closed {
				q.metadataQueue = nil
				clear(q.rebuilding)
			}
			q.rebuildMu.Unlock()
			return
		}
		task := q.metadataQueue[0]
		q.metadataQueue[0] = metadataRebuildTask{}
		q.metadataQueue = q.metadataQueue[1:]
		q.rebuildMu.Unlock()
		if err := q.slots.acquire(q.rebuildCtx, rebuildPriorityPrefetch); err != nil {
			continue
		}
		err := q.rebuildCatalogMetadata(task.sessionID, task.generation)
		q.slots.release()
		q.rebuildMu.Lock()
		if err != nil && q.generation[task.sessionID] == task.generation {
			q.metadataFailures[task.sessionID] = err
		}
		if q.generation[task.sessionID] == task.generation {
			status, message := MetadataReady, ""
			if err != nil {
				status, message = MetadataFailed, err.Error()
			}
			q.observeCatalogLocked(task.sessionID, status, message)
		}
		delete(q.rebuilding, task.sessionID)
		q.rebuildMu.Unlock()
	}
}

// invalidateCatalog fences every metadata task scheduled for an older session
// incarnation. Service calls it before deleting the cache, so a delayed
// task cannot publish a cache entry that makes the deleted session reappear.
func (q *Query) invalidateCatalog(sessionID string) {
	if q == nil {
		return
	}
	q.rebuildMu.Lock()
	q.generation[sessionID]++
	delete(q.metadataFailures, sessionID)
	q.observeCatalogLocked(sessionID, MetadataReady, "")
	q.rebuildMu.Unlock()
}

// A builder already reading the old log can publish after the directory
// moves. Join it before unlinking the derived files. Later builders re-open
// the source under these same locks and see that it is gone.
func (q *Query) retireProjections(sessionID string) {
	history := q.projectionLock("history", sessionID)
	history.Lock()
	q.historyMu.Lock()
	delete(q.historyBuilds, sessionID)
	q.historyMu.Unlock()
	history.Unlock()
	search := q.projectionLock("search", sessionID)
	search.Lock()
	q.searchMu.Lock()
	delete(q.searchBuilds, sessionID)
	q.searchMu.Unlock()
	search.Unlock()
	q.invalidateCatalog(sessionID)
	q.contentMu.Lock()
	for key := range q.contentGrants {
		if strings.HasPrefix(key, sessionID+"\x00") {
			delete(q.contentGrants, key)
		}
	}
	q.contentMu.Unlock()
}

func (q *Query) rebuildCatalogMetadata(sessionID string, generation uint64, callers ...context.Context) error {
	ctx := q.rebuildCtx
	if len(callers) > 0 {
		ctx = callers[0]
	}
	filesystem, ok := q.persistence.(*FilesystemPersistence)
	if !ok {
		return nil
	}
	handle, err := q.persistence.Open(sessionID, ReadOnly)
	if err != nil {
		return err
	}
	defer handle.Close(context.WithoutCancel(ctx))
	sessionDir, err := filesystem.sessionDir(sessionID, true)
	if err != nil {
		return err
	}
	cacheDir := filepath.Join(filesystem.Root, ".query-cache", filepath.Base(sessionDir))
	manifest, err := readManifest(filepath.Join(sessionDir, "manifest.json"))
	if err != nil {
		return err
	}
	metadata, err := reduceCatalogMetadata(ctx, handle, manifest)
	if err != nil {
		return err
	}
	q.rebuildMu.Lock()
	defer q.rebuildMu.Unlock()
	if ctx.Err() != nil || q.rebuildCtx.Err() != nil || q.generation[sessionID] != generation {
		return nil
	}
	// Hold the generation boundary through publication. Deletion invalidates
	// before it moves the directory, so it either wins first or waits until this
	// exact-incarnation cache is completely written and then removes it.
	if err := writeCatalogMetadataForSession(cacheDir, sessionDir, metadata); err != nil {
		return err
	}
	q.catalogPublication++
	q.catalogPublished[sessionID] = q.catalogPublication
	return nil
}

// RefreshMetadata is an explicit management-operation fence. Passive list
// reads never call it; imports and archive candidates need an exact committed
// sequence before they can freeze their optimistic mutation preconditions.
func (q *Query) RefreshMetadata(ctx context.Context, ref SessionRef) (SessionInfo, error) {
	if err := ref.validate(q.hostID); err != nil {
		return SessionInfo{}, err
	}
	q.rebuildMu.Lock()
	generation := q.generation[ref.SessionID]
	q.rebuildMu.Unlock()
	if err := q.rebuildCatalogMetadata(ref.SessionID, generation, ctx); err != nil {
		q.rebuildMu.Lock()
		if q.generation[ref.SessionID] == generation {
			q.observeCatalogLocked(ref.SessionID, MetadataFailed, err.Error())
		}
		q.rebuildMu.Unlock()
		return SessionInfo{}, err
	}
	q.rebuildMu.Lock()
	if q.generation[ref.SessionID] == generation {
		delete(q.metadataFailures, ref.SessionID)
	}
	q.rebuildMu.Unlock()
	return q.Stat(ctx, ref)
}
