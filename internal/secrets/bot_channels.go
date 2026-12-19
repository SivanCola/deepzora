package secrets

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var botChannelWatches struct {
	sync.Mutex
	refs map[string]int
}

type botChannelCredential struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func botChannelValues(entries []botChannelCredential) []Labeled {
	values := make([]Labeled, 0, len(entries))
	for _, entry := range entries {
		values = append(values, Labeled{Label: "BOT_" + entry.ID, Value: entry.Secret})
	}
	return values
}

// InstallBotChannelCredentials protects the shared local bot credential
// namespace, including migration backups and partially written temporary files.
// It also registers the namespace as a host secret path on the given instance
// policy (or the process-wide registry when policy is nil). Read committed
// snapshots on every masking boundary so another app process's edits are
// observed too.
func botChannelSourceKey(dir string) string { return "bot-channels:" + dir }

// RememberBotChannelValues seals newly accepted credentials before a temporary
// file exists, under the same source namespace InstallBotChannelCredentials
// watches so only instance policies protecting this directory include them.
func RememberBotChannelValues(dir string, values []Labeled) {
	registered.Lock()
	defer registered.Unlock()
	key := botChannelSourceKey(dir)
	for _, value := range values {
		holdOwned(value, key)
	}
}

func InstallBotChannelCredentials(dir string, policy *Policy) func() {
	if policy != nil {
		policy.AddHostSecretPaths(dir)
	} else {
		RegisterHostSecretPath(dir)
	}
	botChannelWatches.Lock()
	defer botChannelWatches.Unlock()
	if botChannelWatches.refs == nil {
		botChannelWatches.refs = map[string]int{}
	}
	key := botChannelSourceKey(dir)
	if botChannelWatches.refs[dir] == 0 {
		WatchValuesChecked(key, func() ([]Labeled, error) {
			var values []Labeled
			for _, name := range []string{"connections.json", "connections.pre-members.json"} {
				entries, err := readBotChannelSnapshot(filepath.Join(dir, name))
				if err != nil {
					return values, err
				}
				values = append(values, botChannelValues(entries)...)
			}
			return values, nil
		})
	}
	botChannelWatches.refs[dir]++
	return sync.OnceFunc(func() {
		botChannelWatches.Lock()
		defer botChannelWatches.Unlock()
		botChannelWatches.refs[dir]--
		if botChannelWatches.refs[dir] == 0 {
			delete(botChannelWatches.refs, dir)
			UnwatchValues(key)
		}
	})
}

func readBotChannelSnapshot(path string) ([]botChannelCredential, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("cannot read bot credential snapshot")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	var entries []botChannelCredential
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &entries) != nil {
		return nil, errors.New("invalid bot credential snapshot")
	}
	return entries, nil
}
