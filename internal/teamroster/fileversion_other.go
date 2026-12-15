//go:build !darwin && !linux && !windows

package teamroster

// Size and modification time alone cannot distinguish a replacement
// with restored timestamps. Use the log directly on unsupported platforms.
func readGroupFileVersion(string) (groupFileVersion, bool) {
	return groupFileVersion{}, false
}
