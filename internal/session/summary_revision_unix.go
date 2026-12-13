//go:build darwin || linux

package session

import "golang.org/x/sys/unix"

func readSummaryVersion(path string, index int) (summaryFileVersion, bool) {
	var s unix.Stat_t
	if err := unix.Lstat(path, &s); err != nil {
		// A freshly created session can have a header and an empty log
		// before its first catalog publication. Track absence explicitly.
		return summaryFileVersion{}, index == summaryCatalog && err == unix.ENOENT
	}
	directory := index == summaryDirectory
	kind := uint32(s.Mode) & unix.S_IFMT
	if directory && kind != unix.S_IFDIR || !directory && kind != unix.S_IFREG {
		return summaryFileVersion{}, false
	}
	return summaryFileVersion{uint64(s.Dev), uint64(s.Ino), s.Size, s.Mtim.Nano(), s.Ctim.Nano()}, true
}
