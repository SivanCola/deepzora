package stats

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
)

func TestNewRecorderWithoutCatalogSkipsUsageManager(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	rec := NewRecorderWithoutCatalog(event.Discard, t.TempDir(), "instance")
	if rec == nil || rec.writer == nil {
		t.Fatal("isolated recorder missing writer")
	}
	if rec.writer.usage != nil {
		t.Fatal("isolated recorder started a usage catalog manager")
	}
}
