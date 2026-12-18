package service

import (
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/SivanCola/deepzora/desktop/internal/sessionui"
	"github.com/SivanCola/deepzora/internal/config"
)

// desktopPersistenceState groups process-lifetime stores and their recovery
// coordinator so App does not expose each lifecycle field independently.
type desktopPersistenceState struct {
	desktopSessions            desktopSessionState
	sessionUI                  *sessionui.Store
	sessionPresets             *sessionPresetStore
	manualCreationMu           sync.Mutex
	manualCreationTasks        sync.WaitGroup
	manualCreations            *manualCreationManager
	desktopRecoveryDone        chan struct{}
	desktopRecoveryFailed      atomic.Bool
	beforeSavedTabRecoveryWait func()
}

func newDesktopPersistenceState() desktopPersistenceState {
	return desktopPersistenceState{
		desktopSessions:     newDesktopSessionState(),
		sessionUI:           sessionui.New(config.DesktopSessionUIStatePath()),
		sessionPresets:      newSessionPresetStore(),
		desktopRecoveryDone: make(chan struct{}),
	}
}

func (a *App) startDesktopPersistenceReconciliation() {
	a.goSafe("compactSessionUIAcceptedReceipts", func() {
		if _, err := a.sessionUIStore().CompactAcceptedReceipts(a.bootContext()); err != nil {
			slog.Warn("desktop: compact accepted composer receipts", "err", err)
		}
	})
	a.goSafe("reconcileManualSessionCreations", a.reconcileManualSessionCreations)
}
