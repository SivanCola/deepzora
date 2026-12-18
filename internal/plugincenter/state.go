package plugincenter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/filelock"
	"github.com/SivanCola/deepzora/internal/fileutil"
)

const centerStateVersion = 1

// LockEntry pins one installed official artifact to its exact signed
// descriptor, digest, and enabled state.
type LockEntry struct {
	Descriptor Descriptor `json:"descriptor"`
	Enabled    bool       `json:"enabled"`
}

// CenterState is persisted at <home>/plugin-center.lock.json. Entries are
// sorted by artifact ID and act as the version lock for installed artifacts.
type CenterState struct {
	Version int         `json:"version"`
	Entries []LockEntry `json:"entries"`
	// Removed records artifact IDs uninstalled from this home so runtime module
	// resolution does not resurrect a legacy module from leftover usage files.
	Removed []string `json:"removed,omitempty"`
}

func centerStatePath(home string) string {
	return filepath.Join(home, "plugin-center.lock.json")
}

func loadCenterState(home string) (CenterState, error) {
	var st CenterState
	b, err := os.ReadFile(centerStatePath(home))
	if errors.Is(err, os.ErrNotExist) {
		return CenterState{Version: centerStateVersion}, nil
	}
	if err != nil {
		return CenterState{}, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return CenterState{}, fmt.Errorf("plugincenter: parse state: %w", err)
	}
	if st.Version == 0 {
		st.Version = centerStateVersion
	}
	if st.Version != centerStateVersion {
		return CenterState{}, fmt.Errorf("plugincenter: unsupported state version %d", st.Version)
	}
	sort.SliceStable(st.Entries, func(i, j int) bool {
		return st.Entries[i].Descriptor.ID < st.Entries[j].Descriptor.ID
	})
	st.Removed = sortedUniqueStrings(st.Removed)
	return st, nil
}

var centerStateFileMu sync.RWMutex

func saveCenterState(home string, st CenterState) error {
	if st.Version == 0 {
		st.Version = centerStateVersion
	}
	sort.SliceStable(st.Entries, func(i, j int) bool {
		return st.Entries[i].Descriptor.ID < st.Entries[j].Descriptor.ID
	})
	st.Removed = sortedUniqueStrings(st.Removed)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(centerStatePath(home), b, 0o600)
}

func (st CenterState) entryByID(id string) (int, *LockEntry) {
	for i := range st.Entries {
		if st.Entries[i].Descriptor.ID == id {
			return i, &st.Entries[i]
		}
	}
	return -1, nil
}

func (st CenterState) entryByName(name string) (int, *LockEntry) {
	for i := range st.Entries {
		if st.Entries[i].Descriptor.Name == name {
			return i, &st.Entries[i]
		}
	}
	return -1, nil
}

func (st *CenterState) upsert(entry LockEntry) {
	st.clearRemoved(entry.Descriptor.ID)
	if i, _ := st.entryByID(entry.Descriptor.ID); i >= 0 {
		st.Entries[i] = entry
		return
	}
	st.Entries = append(st.Entries, entry)
	sort.SliceStable(st.Entries, func(i, j int) bool {
		return st.Entries[i].Descriptor.ID < st.Entries[j].Descriptor.ID
	})
}

func (st *CenterState) markRemoved(id string) {
	for _, existing := range st.Removed {
		if existing == id {
			return
		}
	}
	st.Removed = append(st.Removed, id)
}

func (st *CenterState) clearRemoved(id string) {
	filtered := st.Removed[:0]
	for _, existing := range st.Removed {
		if existing != id {
			filtered = append(filtered, existing)
		}
	}
	st.Removed = filtered
}

func sortedUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, value := range in {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func (st *CenterState) removeID(id string) {
	for i := range st.Entries {
		if st.Entries[i].Descriptor.ID == id {
			st.Entries = append(st.Entries[:i], st.Entries[i+1:]...)
			return
		}
	}
}

func centerLockPath(home string) string {
	return filepath.Join(home, ".plugin-market.lock")
}

// acquireCenterLock serializes center writes with catalog transactions.
func acquireCenterLock(ctx context.Context, home string) (func(), error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	lockCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return filelock.Acquire(lockCtx, centerLockPath(home))
}
