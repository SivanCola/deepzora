package session

import (
	"errors"

	"github.com/SivanCola/deepzora/internal/fileops"

	"golang.org/x/sys/windows"
)

// Read identity and ChangeTime through the same handle. A filesystem that
// lacks either field falls back to byte verification.
func readSummaryVersion(path string, index int) (summaryFileVersion, bool) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return summaryFileVersion{}, false
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		missing := errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
		return summaryFileVersion{}, index == summaryCatalog && missing
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return summaryFileVersion{}, false
	}
	directory := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if directory != (index == summaryDirectory) || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return summaryFileVersion{}, false
	}
	changed, err := fileops.WindowsChangeTime(h)
	inode := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	if err != nil || changed == 0 || inode == 0 {
		return summaryFileVersion{}, false
	}
	return summaryFileVersion{
		device: uint64(info.VolumeSerialNumber), inode: inode,
		size:     int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow),
		modified: info.LastWriteTime.Nanoseconds(), changed: changed,
	}, true
}
