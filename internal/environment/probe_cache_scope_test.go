package environment

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestProbeMemoryCacheIsScopedToSnapshotDir(t *testing.T) {
	resetProbeCacheForTest(t, time.Unix(3000, 0))
	dir := t.TempDir()
	toolPath := writeProbeTool(t, filepath.Join(dir, "scopetool"), "version one")
	commands := []string{"scopetool --version"}
	optsA := ProbeOptions{Overrides: map[string]string{"scopetool": toolPath}, SnapshotDir: t.TempDir()}
	optsB := ProbeOptions{Overrides: map[string]string{"scopetool": toolPath}, SnapshotDir: t.TempDir()}

	first := RunProbesWithOptions(context.Background(), commands, optsA)
	if len(first) != 1 || first[0].Output != "version one" {
		t.Fatalf("first probe = %+v, want version one", first)
	}
	writeProbeTool(t, toolPath, "version two")
	cached := RunProbesWithOptions(context.Background(), commands, optsA)
	if len(cached) != 1 || cached[0].Output != "version one" {
		t.Fatalf("same-instance cached probe = %+v, want version one", cached)
	}
	other := RunProbesWithOptions(context.Background(), commands, optsB)
	if len(other) != 1 || other[0].Output != "version two" {
		t.Fatalf("other-instance probe shared cache from first instance: %+v", other)
	}
}
