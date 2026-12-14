package service

// Track local source identities independently of display strings and cursor
// bindings. A subagent hit belongs to its parent, not to a possibly unrelated
// primary session with the same opaque child ID.
func (snap *readSnapshot) rememberSession(id string) {
	if id == "" {
		return
	}
	if snap.sessions == nil {
		snap.sessions = make(map[string]bool)
	}
	snap.sessions[id] = true
}

func (snap *readSnapshot) rememberSources(value any) {
	switch row := value.(type) {
	case SessionMeta:
		snap.rememberSession(row.SessionID)
	case ProjectNode:
		if row.Session != nil {
			snap.rememberSession(row.Session.SessionID)
		}
		for _, child := range row.Children {
			snap.rememberSources(child)
		}
	case HistorySearchHit:
		if row.Catalog == historySessionCatalog {
			snap.rememberSession(row.SessionID)
		}
	}
}

// Drop the root and all coalesced handles. Disposal waits for active
// page reads and removes any spill database outside the store mutex.
func (s *readSnapshotStore) purgeSession(id string) {
	s.mu.Lock()
	for _, job := range s.building {
		job.purged = append(job.purged, id)
	}
	var victims []*readSnapshot
	for key, handle := range s.entries {
		root := handle
		if handle.data != nil {
			root = handle.data
		}
		if root.sessions[id] {
			root.revoked = true
			delete(s.entries, key)
			victims = append(victims, handle)
		}
	}
	s.mu.Unlock()
	for _, snap := range victims {
		s.dispose(snap)
	}
}
