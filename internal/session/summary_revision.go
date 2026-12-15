package session

const (
	summaryDirectory = iota
	summaryManifest
	summaryHeader
	summaryCatalog
	summaryLog
	summarySourceCount
	summaryIdentity // checked only when the list also needs a generation
)

// These paths are derived from the confined directory after sessionDir has
// validated it. Include the directory itself to detect a symlink substitution.
// ctime catches same-length rewrites even when a writer restores the mtime.
type summaryRevision struct {
	root  string
	paths [summarySourceCount]string
	files [summarySourceCount]summaryFileVersion
}

type summaryFileVersion struct {
	device, inode           uint64
	size, modified, changed int64
}

func newSummaryRevision(root string, paths [summarySourceCount]string) *summaryRevision {
	r := &summaryRevision{root: root, paths: paths}
	for i, path := range paths {
		stamp, ok := readSummaryVersion(path, i)
		if !ok {
			return nil
		}
		r.files[i] = stamp
	}
	return r
}

func (r *summaryRevision) current(root string) bool {
	if r == nil || root != r.root {
		return false
	}
	for i, path := range r.paths {
		if stamp, ok := readSummaryVersion(path, i); !ok || stamp != r.files[i] {
			return false
		}
	}
	return true
}
