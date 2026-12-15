//go:build darwin || linux

package teamroster

import "golang.org/x/sys/unix"

func readGroupFileVersion(path string) (groupFileVersion, bool) {
	var info unix.Stat_t
	if err := unix.Stat(path, &info); err != nil {
		return groupFileVersion{}, false
	}
	if uint32(info.Mode)&unix.S_IFMT != unix.S_IFREG {
		return groupFileVersion{}, false
	}
	return groupFileVersion{
		Valid: true, Device: uint64(info.Dev), Inode: uint64(info.Ino),
		Size: info.Size, Modified: info.Mtim.Nano(), Changed: info.Ctim.Nano(),
	}, true
}
