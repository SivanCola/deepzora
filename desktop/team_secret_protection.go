package service

import (
	"context"
	"errors"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type teamKeyHost interface {
	config.TeamKeyStore
	teamKeyBackend(context.Context) string
}

type teamKeyResponse struct {
	Backend string `json:"backend"`
	Data    []byte `json:"data,omitempty"`
}

// This reverse request is not part of the renderer's command registry. Never
// send a user's secret or include a host error or payload in diagnostics.
func (h rpcNativeHost) requestTeamKey(ctx context.Context, action string, data []byte) (teamKeyResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var result teamKeyResponse
	if err := h.server.Request(ctx, "host/team.key", map[string]any{"action": action, "data": data}, &result); err != nil {
		return teamKeyResponse{}, config.ErrTeamKeyLocked
	}
	switch result.Backend {
	case "keychain", "dpapi", "secret_service", "kwallet":
		return result, nil
	default:
		return teamKeyResponse{}, config.ErrTeamKeyLocked
	}
}
func (h rpcNativeHost) teamKeyBackend(ctx context.Context) string {
	result, _ := h.requestTeamKey(ctx, "probe", nil)
	return result.Backend
}
func (h rpcNativeHost) SealTeamKey(ctx context.Context, key []byte) ([]byte, error) {
	result, err := h.requestTeamKey(ctx, "seal", key)
	return result.Data, err
}
func (h rpcNativeHost) OpenTeamKey(ctx context.Context, wrapped []byte) ([]byte, error) {
	result, err := h.requestTeamKey(ctx, "open", wrapped)
	return result.Data, err
}

func (a *App) teamSecretSlots() config.TeamSecretSlots {
	s := config.DefaultTeamSecretSlots()
	s.Vault = &a.teamState.vault
	return s
}

func (a *App) unlockTeamSecrets(ctx context.Context, create bool) error {
	host, _ := a.nativeHost().(teamKeyHost)
	slots := a.teamSecretSlots()
	if create {
		// The roster and protected slots can live on separate volumes. An
		// empty slot directory alone does not establish first use.
		book, err := desktopTeamStore().TeamSecrets()
		if err != nil {
			return err
		}
		create = !usesTeamProtection(book)
	}
	return slots.Vault.Unlock(ctx, slots.Dir, host, create)
}

type TeamSecretStorageView struct {
	Backend string `json:"backend"`
	Status  string `json:"status"`
}

// CheckTeamSecretStorage is requested on opening the credential editor and
// explicitly on retry. Ordinary metadata refreshes never open a system prompt.
func (a *App) CheckTeamSecretStorage() TeamSecretStorageView {
	view := TeamSecretStorageView{Status: "unavailable"}
	if err := a.requireTeamModule(); err != nil {
		return view
	}
	if !teamSecretMaskingReady() {
		return view
	}
	host, ok := a.nativeHost().(teamKeyHost)
	if !ok {
		return view
	}
	ctx := a.bootContext()
	view.Backend = host.teamKeyBackend(ctx)
	book, err := desktopTeamStore().TeamSecrets()
	if err != nil {
		view.Status = "damaged"
		return view
	}
	if usesTeamProtection(book) {
		if err := a.unlockTeamSecrets(ctx, false); err != nil {
			view.Status = "locked"
			if errors.Is(err, config.ErrTeamKeyInvalid) {
				view.Status = "damaged"
			}
			return view
		}
		_ = a.secretMask()
		if !verifiedTeamSlots(a.teamSecretSlots(), book) {
			view.Status = "damaged"
			return view
		}
	}
	if view.Backend != "" {
		view.Status = "ready"
	}
	return view
}

func usesTeamProtection(book teamroster.TeamSecretBook) bool {
	for _, sc := range book.Secrets {
		if config.TeamSecretStorage(sc.Slot) == config.TeamSecretProtected {
			return true
		}
	}
	for _, sc := range book.Retired {
		if config.TeamSecretStorage(sc.Slot) == config.TeamSecretProtected {
			return true
		}
	}
	return false
}

func verifiedTeamSlots(slots config.TeamSecretSlots, book teamroster.TeamSecretBook) bool {
	for _, sc := range book.Secrets {
		if _, err := slots.Read(sc.Slot); err != nil && !errors.Is(err, config.ErrTeamSessionExpired) {
			return false
		}
	}
	for _, sc := range book.Retired {
		if _, err := slots.Read(sc.Slot); err != nil && !errors.Is(err, config.ErrTeamSessionExpired) {
			return false
		}
	}
	return true
}

func (a *App) restoreTeamSecrets(ctx context.Context) {
	if b, err := desktopTeamStore().TeamSecrets(); err == nil && usesTeamProtection(b) {
		_ = a.unlockTeamSecrets(ctx, false)
		_ = a.secretMask()
	}
}

// Command admission rechecks the system store after the current roster and
// explicit grants have been checked. Redaction uses the local snapshot path.
func (a *App) readTeamCommandSlot(ctx context.Context, slot string) (string, error) {
	if config.TeamSecretStorage(slot) == config.TeamSecretProtected {
		if err := a.unlockTeamSecrets(ctx, false); err != nil {
			return "", err
		}
	}
	return a.teamSecretSlots().Read(slot)
}
