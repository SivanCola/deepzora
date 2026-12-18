//go:build windows

package teamroster

import (
	"github.com/SivanCola/deepzora/internal/fileops"

	"golang.org/x/sys/windows"
)

func readGroupFileVersion(path string) (groupFileVersion, bool) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return groupFileVersion{}, false
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return groupFileVersion{}, false
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return groupFileVersion{}, false
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return groupFileVersion{}, false
	}
	inode := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	changed, _ := fileops.WindowsChangeTime(h)
	return groupFileVersion{
		Valid:  inode != 0 && changed != 0,
		Device: uint64(info.VolumeSerialNumber), Inode: inode,
		Size:     int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow),
		Modified: info.LastWriteTime.Nanoseconds(), Changed: changed,
	}, inode != 0 && changed != 0
}
