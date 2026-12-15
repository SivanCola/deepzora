//go:build !darwin && !linux && !windows

package session

// Without a change clock, rely on the byte-verified index. File length
// and modification time alone cannot identify an external rewrite.
func readSummaryVersion(string, int) (summaryFileVersion, bool) {
	return summaryFileVersion{}, false
}
