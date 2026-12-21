package plugin

import "testing"

func TestStdioShellPATHCacheKeyIncludesInstanceEnvironment(t *testing.T) {
	base := []string{"PATH=/bin", "SHELL=/bin/sh", "HOME=/home/a"}
	other := []string{"PATH=/bin", "SHELL=/bin/sh", "HOME=/home/b"}
	reordered := []string{"HOME=/home/a", "SHELL=/bin/sh", "PATH=/bin"}
	a := stdioShellPATHCacheKey("/bin/sh", "/bin", base)
	b := stdioShellPATHCacheKey("/bin/sh", "/bin", other)
	c := stdioShellPATHCacheKey("/bin/sh", "/bin", reordered)
	if a == b {
		t.Fatal("shell PATH cache key ignored differing instance environment")
	}
	if a != c {
		t.Fatal("shell PATH cache key changed with environment ordering")
	}
}
