//go:build windows

package service

import "testing"

func TestApplyDesktopProcessIdentityIsLinked(t *testing.T) {
	// The identity application runs only in packaged Windows desktop starts;
	// keep the entry point linked and callable in the Windows test build.
	var apply func() = applyDesktopProcessIdentity
	if apply == nil {
		t.Fatal("applyDesktopProcessIdentity is unavailable")
	}
}
