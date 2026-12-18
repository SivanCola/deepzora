package cli

import (
	"time"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/memory"
)

func renderMemory(width int, set *memory.Set) string {
	return viewProtectLines(control.RenderMemorySummary(set, time.Now().UTC()), width)
}
