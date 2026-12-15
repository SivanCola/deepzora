package secrets

import "errors"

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
	registered.Lock()
	defer registered.Unlock()
	for _, source := range registered.sources {
		if source.failed {
			return errors.New("secret masking source unavailable; new outbound requests are blocked until storage is repaired")
		}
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
	}
	registered.snapshot = nil
	registered.epoch++
}
