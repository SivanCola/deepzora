// Package migration implements a copy-only, staged user-data migration between
// a legacy Deepzora data root and a new layout. It records a manifest before
// touching target state, keeps one writer/scheduler authority, resumes after
// interruption from the last confirmed stage, and never falls back to
// plaintext when a credential file is unreadable.
package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/internal/filelock"
	"github.com/SivanCola/deepzora/internal/fileutil"
)

const ManifestVersion = 1

type Stage string

const (
	StagePrepared   Stage = "prepared"
	StageOldStopped Stage = "old_stopped"
	StageVerified   Stage = "verified"
	StageNewActive  Stage = "new_active"
	StageCompleted  Stage = "completed"
	StageRolledBack Stage = "rolled_back"
)

var (
	ErrInvalidState         = errors.New("migration: invalid stage transition")
	ErrOldWriterActive      = errors.New("migration: legacy writer is still active")
	ErrCredentialUnreadable = errors.New("migration: credential file is unreadable; refusing plaintext fallback")
	ErrVerification         = errors.New("migration: verification failed")
	ErrTargetConflict       = errors.New("migration: target contains data that does not match the verified manifest")
	ErrManifestMissing      = errors.New("migration: manifest not found")
	ErrSourceChanged        = errors.New("migration: source changed after preparation; refusing stale copy")
)

type Options struct {
	SourceRoot string
	TargetRoot string
	WorkDir    string
	// OldWriterLock is the lock the legacy process holds while writing.
	// Empty uses <SourceRoot>/.migration-legacy-writer.lock.
	OldWriterLock string
	Now           func() time.Time
	// Fault injects a failure at a named step for interruption drill tests.
	Fault func(step string) error
}

type Item struct {
	Path             string `json:"path"`
	Kind             string `json:"kind"`
	Size             int64  `json:"size"`
	Mode             uint32 `json:"mode"`
	SHA256           string `json:"sha256"`
	LegacyCompatible bool   `json:"legacyCompatible"`
	Secret           bool   `json:"secret,omitempty"`
}

type Usage struct {
	TeamRoster       bool `json:"teamRoster,omitempty"`
	BotChannels      bool `json:"botChannels,omitempty"`
	HeartbeatTasks   bool `json:"heartbeatTasks,omitempty"`
	BrowserProfile   bool `json:"browserProfile,omitempty"`
	Plugins          bool `json:"plugins,omitempty"`
	PendingApprovals bool `json:"pendingApprovals,omitempty"`
}

type Manifest struct {
	Version       int             `json:"version"`
	TransactionID string          `json:"transactionId"`
	CreatedAt     string          `json:"createdAt"`
	Stage         Stage           `json:"stage"`
	SourceRoot    string          `json:"sourceRoot"`
	TargetRoot    string          `json:"targetRoot"`
	WorkDir       string          `json:"workDir"`
	Items         []Item          `json:"items"`
	Usage         Usage           `json:"usage"`
	Rollback      *RollbackRecord `json:"rollback,omitempty"`
}

type RollbackRecord struct {
	CompletedAt          string `json:"completedAt"`
	NewVersionBackup     string `json:"newVersionBackup"`
	LegacyCompatibleCopy string `json:"legacyCompatibleCopy"`
}

type Migrator struct {
	opts Options
}

func New(opts Options) (*Migrator, error) {
	source, err := filepath.Abs(strings.TrimSpace(opts.SourceRoot))
	if err != nil {
		return nil, err
	}
	target, err := filepath.Abs(strings.TrimSpace(opts.TargetRoot))
	if err != nil {
		return nil, err
	}
	work := strings.TrimSpace(opts.WorkDir)
	if work == "" {
		work = filepath.Join(filepath.Dir(target), ".deepzora-migration")
	}
	if work, err = filepath.Abs(work); err != nil {
		return nil, err
	}
	if source == target || source == work || target == work {
		return nil, errors.New("migration: source, target and work directories must be distinct")
	}
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("migration: source root: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("migration: source root is not a directory")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	opts.SourceRoot, opts.TargetRoot, opts.WorkDir = source, target, work
	if strings.TrimSpace(opts.OldWriterLock) == "" {
		opts.OldWriterLock = filepath.Join(source, ".migration-legacy-writer.lock")
	} else if opts.OldWriterLock, err = filepath.Abs(opts.OldWriterLock); err != nil {
		return nil, err
	}
	return &Migrator{opts: opts}, nil
}

func (m *Migrator) lock(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(m.opts.WorkDir, 0o700); err != nil {
		return nil, err
	}
	return filelock.Acquire(ctx, filepath.Join(m.opts.WorkDir, "migration.lock"))
}

func (m *Migrator) fault(step string) error {
	if m.opts.Fault != nil {
		return m.opts.Fault(step)
	}
	return nil
}

// Plan scans the legacy root without writing anything. Unreadable files fail
// closed; credential files never fall back to a plaintext substitute.
func (m *Migrator) Plan() (*Manifest, error) {
	items := []Item{}
	usage := Usage{}
	err := filepath.WalkDir(m.opts.SourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == ".migration-legacy-writer.lock" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(m.opts.SourceRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == filepath.Base(m.opts.OldWriterLock) {
			return nil
		}
		if strings.HasSuffix(rel, ".lock") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		sum, err := fileSHA256(path)
		if err != nil {
			if isSecretPath(rel) {
				return fmt.Errorf("%w: %s: %v", ErrCredentialUnreadable, rel, err)
			}
			return fmt.Errorf("migration: read %s: %w", rel, err)
		}
		kind := classify(rel)
		secret := isSecretPath(rel)
		if secret && info.Mode().Perm()&0o077 != 0 {
			// Record the loose mode but keep the file; callers may tighten it
			// before copy. We never rewrite a credential file as plaintext.
		}
		items = append(items, Item{
			Path: rel, Kind: kind, Size: info.Size(), Mode: uint32(info.Mode().Perm()),
			SHA256: sum, LegacyCompatible: legacyCompatible(rel), Secret: secret,
		})
		updateUsage(&usage, rel, kind, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	manifest := &Manifest{
		Version: ManifestVersion, CreatedAt: m.opts.Now().UTC().Format(time.RFC3339),
		SourceRoot: m.opts.SourceRoot, TargetRoot: m.opts.TargetRoot, WorkDir: m.opts.WorkDir,
		Items: items, Usage: usage,
	}
	manifest.TransactionID = manifestDigest(manifest)
	return manifest, nil
}

func manifestDigest(manifest *Manifest) string {
	h := sha256.New()
	_, _ = io.WriteString(h, manifest.SourceRoot+"\n"+manifest.TargetRoot+"\n")
	for _, item := range manifest.Items {
		_, _ = io.WriteString(h, item.Path+"\x00"+item.SHA256+"\x00"+item.Kind+"\n")
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Prepare writes the manifest and a verified staging copy. It is idempotent:
// an interrupted staging copy is replaced from scratch.
func (m *Migrator) Prepare(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.Plan()
	if err != nil {
		return nil, err
	}
	staging := m.stagingDir()
	if err := os.RemoveAll(staging); err != nil {
		return nil, err
	}
	if err := m.copyTree(m.opts.SourceRoot, staging, manifest.Items); err != nil {
		_ = os.RemoveAll(staging)
		return nil, err
	}
	if err := verifyItems(staging, manifest.Items); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("%w: staged copy: %v", ErrVerification, err)
	}
	if err := m.fault("prepared"); err != nil {
		return nil, err
	}
	manifest.Stage = StagePrepared
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// StopOld requires the legacy writer lock to be free, then records old_stopped.
func (m *Migrator) StopOld(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageOldStopped || manifest.Stage == StageVerified || manifest.Stage == StageNewActive || manifest.Stage == StageCompleted {
		return manifest, nil
	}
	if manifest.Stage != StagePrepared {
		return nil, fmt.Errorf("%w: stop-old from %q", ErrInvalidState, manifest.Stage)
	}
	releaseOld, err := m.acquireLegacyWriterLock(ctx)
	if err != nil {
		return nil, err
	}
	if err := m.ensureNoLegacyRuntimeLocks(); err != nil {
		releaseOld()
		return nil, err
	}
	if err := m.sourceMatchesManifest(manifest); err != nil {
		releaseOld()
		return nil, err
	}
	releaseOld()
	if err := m.fault("old_stopped"); err != nil {
		return nil, err
	}
	manifest.Stage = StageOldStopped
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// ensureNoLegacyRuntimeLocks also refuses a legacy runtime that still holds
// one of its real lock files (session writer, ownership, stats, team, etc.).
// An old app does not know the migration-specific lock, so its existing
// advisory locks remain the authoritative proof that it has stopped writing.
func (m *Migrator) ensureNoLegacyRuntimeLocks() error {
	var held []string
	err := filepath.WalkDir(m.opts.SourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".lock") {
			return nil
		}
		if path == m.opts.OldWriterLock {
			return nil
		}
		release, lockErr := filelock.TryAcquire(path)
		if lockErr == nil {
			release()
			return nil
		}
		if errors.Is(lockErr, filelock.ErrHeld) {
			held = append(held, path)
			return nil
		}
		// A lock file that cannot be inspected is treated as active rather
		// than silently allowing a second writer.
		return fmt.Errorf("%w: %s: %v", ErrOldWriterActive, path, lockErr)
	})
	if err != nil {
		return err
	}
	if len(held) > 0 {
		sort.Strings(held)
		return fmt.Errorf("%w: legacy lock held: %s", ErrOldWriterActive, strings.Join(held, ", "))
	}
	return nil
}

func (m *Migrator) acquireLegacyWriterLock(ctx context.Context) (func(), error) {
	lockCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	releaseOld, err := filelock.Acquire(lockCtx, m.opts.OldWriterLock)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOldWriterActive, err)
	}
	return releaseOld, nil
}

// sourceMatchesManifest detects legacy writes that happened after Prepare so
// an older in-flight copy is never promoted over newer source data.
func (m *Migrator) sourceMatchesManifest(manifest *Manifest) error {
	current, err := m.Plan()
	if err != nil {
		return err
	}
	if current.TransactionID != manifest.TransactionID {
		return ErrSourceChanged
	}
	return nil
}

// VerifyCopy re-checks the staged copy against the manifest.
func (m *Migrator) VerifyCopy(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageVerified || manifest.Stage == StageNewActive || manifest.Stage == StageCompleted {
		return manifest, nil
	}
	if manifest.Stage != StageOldStopped {
		return nil, fmt.Errorf("%w: verify from %q", ErrInvalidState, manifest.Stage)
	}
	if err := verifyItems(m.stagingDir(), manifest.Items); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrVerification, err)
	}
	if err := m.fault("verified"); err != nil {
		return nil, err
	}
	manifest.Stage = StageVerified
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// Takeover atomically swaps the verified staging directory into the target.
// An existing target is backed up under the work directory first; a repeated
// takeover after a crash recognizes an already-moved target as success.
func (m *Migrator) Takeover(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageNewActive || manifest.Stage == StageCompleted {
		return manifest, nil
	}
	if manifest.Stage != StageVerified {
		return nil, fmt.Errorf("%w: takeover from %q", ErrInvalidState, manifest.Stage)
	}
	staging := m.stagingDir()
	_, stagingErr := os.Stat(staging)
	targetExists := dirExists(m.opts.TargetRoot)
	if stagingErr != nil {
		if targetExists {
			if err := verifyItems(m.opts.TargetRoot, manifest.Items); err == nil {
				manifest.Stage = StageNewActive
				return manifest, m.saveManifest(manifest)
			}
		}
		return nil, fmt.Errorf("%w: staging directory is missing", ErrVerification)
	}
	if err := os.MkdirAll(filepath.Dir(m.opts.TargetRoot), 0o755); err != nil {
		return nil, err
	}
	releaseOld, err := m.acquireLegacyWriterLock(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseOld()
	if err := m.ensureNoLegacyRuntimeLocks(); err != nil {
		return nil, err
	}
	if err := m.fault("before-takeover"); err != nil {
		return nil, err
	}
	if targetExists {
		backup := filepath.Join(m.opts.WorkDir, "previous-target")
		_ = os.RemoveAll(backup)
		if err := os.Rename(m.opts.TargetRoot, backup); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(staging, m.opts.TargetRoot); err != nil {
		return nil, err
	}
	if err := m.fault("after-rename"); err != nil {
		return nil, err
	}
	if err := m.fault("before-state"); err != nil {
		return nil, err
	}
	manifest.Stage = StageNewActive
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// Complete closes the migration after the new version has taken over.
func (m *Migrator) Complete(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageCompleted {
		return manifest, nil
	}
	if manifest.Stage != StageNewActive {
		return nil, fmt.Errorf("%w: complete from %q", ErrInvalidState, manifest.Stage)
	}
	if err := m.fault("completed"); err != nil {
		return nil, err
	}
	manifest.Stage = StageCompleted
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// Run executes the full preparation → stop old → verify → takeover → complete
// sequence. Calling Run again resumes from the last confirmed stage.
func (m *Migrator) Run(ctx context.Context) (*Manifest, error) {
	manifest, err := m.loadManifest()
	if errors.Is(err, ErrManifestMissing) {
		manifest, err = m.Prepare(ctx)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if manifest.Stage == StagePrepared {
		if matchErr := m.sourceMatchesManifest(manifest); errors.Is(matchErr, ErrSourceChanged) {
			manifest, err = m.Prepare(ctx)
			if err != nil {
				return nil, err
			}
		} else if matchErr != nil {
			return nil, matchErr
		}
	}
	manifest, err = m.StopOld(ctx)
	if errors.Is(err, ErrSourceChanged) {
		manifest, err = m.Prepare(ctx)
		if err != nil {
			return nil, err
		}
		manifest, err = m.StopOld(ctx)
	}
	if err != nil {
		return manifest, err
	}
	for _, step := range []func(context.Context) (*Manifest, error){
		m.VerifyCopy, m.Takeover, m.Complete,
	} {
		manifest, err = step(ctx)
		if err != nil {
			return manifest, err
		}
	}
	return manifest, nil
}

// Resume loads the manifest and continues from the last confirmed stage.
func (m *Migrator) Resume(ctx context.Context) (*Manifest, error) {
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageCompleted || manifest.Stage == StageRolledBack {
		return manifest, nil
	}
	return m.Run(ctx)
}

// Rollback preserves all new-version data under the work directory, then
// writes a legacy-compatible copy containing only files the old version can
// read. The original source tree is never modified.
func (m *Migrator) Rollback(ctx context.Context) (*Manifest, error) {
	release, err := m.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, err := m.loadManifest()
	if err != nil {
		return nil, err
	}
	if manifest.Stage == StageRolledBack {
		return manifest, nil
	}
	if manifest.Stage != StageNewActive && manifest.Stage != StageCompleted {
		return nil, fmt.Errorf("%w: rollback from %q", ErrInvalidState, manifest.Stage)
	}
	if err := m.fault("before-rollback-copy"); err != nil {
		return nil, err
	}
	rollbackRoot := filepath.Join(m.opts.WorkDir, "rollback")
	newBackup := filepath.Join(rollbackRoot, "new-version")
	legacyCopy := filepath.Join(rollbackRoot, "legacy-compatible")
	_ = os.RemoveAll(newBackup)
	_ = os.RemoveAll(legacyCopy)
	if err := m.copyFullTree(m.opts.TargetRoot, newBackup); err != nil {
		return nil, err
	}
	if err := m.copyLegacyCompatible(newBackup, legacyCopy); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(legacyCopy, 0o700); err != nil {
		return nil, err
	}
	if err := m.fault("after-rollback-copy"); err != nil {
		return nil, err
	}
	manifest.Stage = StageRolledBack
	manifest.Rollback = &RollbackRecord{
		CompletedAt:      m.opts.Now().UTC().Format(time.RFC3339),
		NewVersionBackup: newBackup, LegacyCompatibleCopy: legacyCopy,
	}
	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

func (m *Migrator) stagingDir() string   { return filepath.Join(m.opts.WorkDir, "staging") }
func (m *Migrator) manifestPath() string { return filepath.Join(m.opts.WorkDir, "manifest.json") }

func (m *Migrator) saveManifest(manifest *Manifest) error {
	if err := os.MkdirAll(m.opts.WorkDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.AtomicWriteFileStrict(m.manifestPath(), append(raw, '\n'), 0o600)
}

func (m *Migrator) loadManifest() (*Manifest, error) {
	raw, err := os.ReadFile(m.manifestPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrManifestMissing
	}
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	if manifest.Version != ManifestVersion {
		return nil, fmt.Errorf("migration: unsupported manifest version %d", manifest.Version)
	}
	return &manifest, nil
}

func verifyItems(root string, items []Item) error {
	for _, item := range items {
		path := filepath.Join(root, filepath.FromSlash(item.Path))
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("%s: %w", item.Path, err)
		}
		if info.Size() != item.Size {
			return fmt.Errorf("%s: size changed %d != %d", item.Path, info.Size(), item.Size)
		}
		sum, err := fileSHA256(path)
		if err != nil {
			return err
		}
		if sum != item.SHA256 {
			return fmt.Errorf("%s: digest mismatch", item.Path)
		}
	}
	return nil
}

func (m *Migrator) copyTree(source, dest string, items []Item) error {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	for _, item := range items {
		if err := m.fault("copy:" + item.Path); err != nil {
			return err
		}
		src := filepath.Join(source, filepath.FromSlash(item.Path))
		dst := filepath.Join(dest, filepath.FromSlash(item.Path))
		if err := copyFile(src, dst, os.FileMode(item.Mode)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Migrator) copyFullTree(source, dest string) error {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if err := m.fault("rollback-copy:" + filepath.ToSlash(rel)); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func (m *Migrator) copyLegacyCompatible(source, dest string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !entry.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if !legacyCompatible(filepath.ToSlash(rel)) {
			return nil
		}
		if err := m.fault("rollback-legacy-copy:" + filepath.ToSlash(rel)); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, filepath.Join(dest, rel), info.Mode().Perm())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func classify(rel string) string {
	first, _, _ := strings.Cut(rel, "/")
	lower := strings.ToLower(rel)
	switch {
	case rel == ".env" || strings.Contains(lower, "secret") || strings.HasPrefix(rel, "credentials"):
		return "credentials"
	case rel == "config.toml" || strings.HasSuffix(rel, "deepzora.toml"):
		return "config"
	case isSessionPath(rel):
		return "sessions"
	case strings.HasPrefix(rel, "memory/"):
		return "memory"
	case strings.HasPrefix(rel, "plugins/") || rel == "plugin-packages.json":
		return "plugins"
	case strings.HasPrefix(rel, "bot-channels/"):
		return "channels"
	case strings.HasPrefix(rel, "team/"):
		return "team"
	case rel == "heartbeat-tasks.json":
		return "scheduler"
	case strings.HasPrefix(rel, "browser/"):
		return "browser"
	case strings.HasPrefix(rel, "archive/"):
		return "archive"
	case strings.HasPrefix(rel, "stats/"):
		return "stats"
	default:
		return first
	}
}

// isSessionPath recognizes both the current session root and legacy v0.0.16
// layouts: top-level sessions-v4/, per-project projects/<id>/sessions-v4/,
// desktop-sessions-v5/by-id/, desktop-tabs.json, and the desktop
// workspace/UI state files.
func isSessionPath(rel string) bool {
	if strings.HasPrefix(rel, "sessions/") || strings.HasPrefix(rel, "sessions-v4/") || strings.HasPrefix(rel, "desktop-sessions-v5/by-id/") {
		return true
	}
	if strings.Contains(rel, "/sessions/") || strings.Contains(rel, "/sessions-v4/") || strings.Contains(rel, "/desktop-sessions-v5/by-id/") {
		return true
	}
	return rel == "desktop/workspace-state-v1.json" || rel == "desktop/session-ui-v1.sqlite" || rel == "desktop-tabs.json"
}

func isSecretPath(rel string) bool {
	lower := strings.ToLower(rel)
	return lower == ".env" || strings.Contains(lower, "secret") || strings.HasPrefix(lower, "credentials") || strings.HasPrefix(lower, "bot-channels/") && strings.HasSuffix(lower, "connections.json")
}

func legacyCompatible(rel string) bool {
	rel = filepath.ToSlash(rel)
	return !(strings.HasPrefix(rel, "rust-desktop/") || strings.HasPrefix(rel, ".new-version-only/") || strings.HasPrefix(rel, "module-center/"))
}

func updateUsage(usage *Usage, rel, kind, path string) {
	switch kind {
	case "team":
		if strings.HasSuffix(rel, "team/roster.json") && jsonCollectionNonEmpty(path, "agents", "groups") {
			usage.TeamRoster = true
		}
	case "channels":
		if strings.HasSuffix(rel, "connections.json") && jsonCollectionNonEmpty(path, "") {
			usage.BotChannels = true
		}
	case "scheduler":
		if jsonCollectionNonEmpty(path, "tasks") {
			usage.HeartbeatTasks = true
		}
	case "browser":
		usage.BrowserProfile = true
	case "plugins":
		usage.Plugins = true
	case "sessions":
		lower := strings.ToLower(rel)
		if strings.Contains(lower, "approval") {
			usage.PendingApprovals = true
		} else if strings.Contains(lower, "inbox") {
			// Legacy session inbox manifests exist even when empty; only count
			// listed items or non-manifest inbox artifacts as pending work.
			if strings.HasSuffix(lower, "/manifest.json") || lower == "manifest.json" {
				usage.PendingApprovals = jsonCollectionNonEmpty(path, "items")
			} else {
				usage.PendingApprovals = true
			}
		}
	}
}

// jsonCollectionNonEmpty reports whether a JSON file is a non-empty array, or
// (when field is empty) a non-empty top-level array/object, or has a non-empty
// named array field. Missing, unreadable, malformed or empty collections do
// not prove module usage.
func jsonCollectionNonEmpty(path string, fields ...string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var value json.RawMessage = raw
	if len(fields) == 0 || (len(fields) == 1 && fields[0] == "") {
		var array []json.RawMessage
		if json.Unmarshal(value, &array) == nil {
			return len(array) > 0
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(value, &object) == nil {
			return len(object) > 0
		}
		return false
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(value, &object) != nil {
		return false
	}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		member, ok := object[field]
		if !ok {
			continue
		}
		var array []json.RawMessage
		if json.Unmarshal(member, &array) == nil && len(array) > 0 {
			return true
		}
	}
	return false
}
