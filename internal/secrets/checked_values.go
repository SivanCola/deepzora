package secrets

import (
	"errors"
	"strings"
)

// A read may finish after the owner leaves or a new owner uses the same key.
// Keep its result on that registration so only live sources affect the gate.
type valueSource struct {
	read func() ([]Labeled, error)
	// Guarded by registered. Only a scan begun after a failure can clear it.
	failedThrough uint64
	failed        bool
}

// WatchValuesChecked seals new secret-bearing executions and model requests
// when the authoritative namespace cannot be read. Previously held values
// remain masked for in-flight work and retained history.
func WatchValuesChecked(key string, read func() ([]Labeled, error)) {
	// Wait for a successful read of this registration before admitting work.
	registerSource(key, &valueSource{read: read, failed: true})
}

func registerSource(key string, source *valueSource) {
	registered.Lock()
	defer registered.Unlock()
	if registered.sources == nil {
		registered.sources = map[string]*valueSource{}
	}
	registered.sources[key] = source
}

func BoundaryError() error {
	return BoundaryErrorFor(nil)
}

// BoundaryErrorFor reports a failed secret source owned by this instance
// policy. A non-nil policy only inspects sources whose namespace overlaps the
// policy's protected host secret paths, so another instance's unreadable
// credential store cannot block this instance's outbound work. A nil policy
// keeps the legacy process-wide check.
func BoundaryErrorFor(policy *Policy) error {
	registered.Lock()
	defer registered.Unlock()
	for key, source := range registered.sources {
		if !source.failed {
			continue
		}
		if policy != nil {
			_, path, ok := strings.Cut(key, ":")
			if !ok || path == "" || !policy.HostSecretTree(path) {
				continue
			}
		}
		return errors.New("secret masking source unavailable; new outbound requests are blocked until storage is repaired")
	}
	return nil
}

func UnwatchValues(key string) {
	registered.Lock()
	delete(registered.sources, key)
	registered.Unlock()
}

// ForgetValues is only for an independently confirmed retirement action.
// The owner removes these values from its persisted source before calling it.
func ForgetValues(values []Labeled) {
	registered.Lock()
	defer registered.Unlock()
	for _, value := range values {
		delete(registered.held, value)
		delete(registered.owners, value)
	}
	registered.snapshot = nil
	registered.policySnapshots = nil
	registered.epoch++
}
