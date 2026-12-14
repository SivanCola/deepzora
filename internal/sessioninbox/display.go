package sessioninbox

// DisplaySnapshot is a bounded, value-only view of the queue. It cannot expose
// mutable slices, message bodies or the backing manifest to a renderer.
type DisplaySnapshot struct {
	Count  int
	Paused bool
	Head   [3]DisplayItem
}

type DisplayItem struct {
	ID      string
	State   InboxState
	Preview string
}

// Display never opens storage, takes a transaction lock or waits for Store.mu.
// Decisions and edits must still use the authoritative inbox APIs.
func (s *Store) Display() DisplaySnapshot {
	if s != nil {
		if view := s.display.Load(); view != nil {
			return *view
		}
	}
	return DisplaySnapshot{}
}

func (s *Store) publishDisplayLocked(m *manifest) {
	view := DisplaySnapshot{Count: len(m.Items), Paused: m.Paused || m.SchemaVersion > SchemaVersion}
	for i := range min(len(view.Head), len(m.Items)) {
		item := m.Items[i]
		view.Head[i] = DisplayItem{ID: item.ID, State: item.State, Preview: item.Preview}
	}
	if old := s.display.Load(); old == nil || *old != view {
		s.display.Store(&view)
	}
}

// RefreshDisplay observes other processes off the event loop. A busy inbox
// or a failed read leaves the last good display intact. It never takes over
// another writer's work or changes the authoritative in-memory manifest.
func (s *Store) RefreshDisplay() {
	if s == nil || !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()
	if m, err := s.tryFreshManifestLocked(); err == nil {
		s.publishDisplayLocked(m)
	}
}
