//go:build windows

package service

import (
	"reflect"
	"runtime"
	"testing"
)

func TestApplyDesktopProcessIdentityIsLinked(t *testing.T) {
	// The identity application runs only in packaged Windows desktop starts;
	// keep the entry point linked and callable in the Windows test build.
	fn := runtime.FuncForPC(reflect.ValueOf(applyDesktopProcessIdentity).Pointer())
	if fn == nil || fn.Name() == "" {
		t.Fatal("applyDesktopProcessIdentity is unavailable")
	}
}
