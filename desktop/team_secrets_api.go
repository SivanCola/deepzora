package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
	"slices"
	"time"
)

type TeamSecretMetadata struct {
	Name      string    `json:"name"`
	Purpose   string    `json:"purpose"`
	Agents    []string  `json:"agents"`
	UpdatedAt time.Time `json:"updatedAt"`
	Storage   string    `json:"storage,omitempty"`
	Expired   bool      `json:"expired,omitempty"`
}
type TeamSecretsView struct {
	Available        bool                           `json:"available"`
	Revision         uint64                         `json:"revision"`
	RosterRevision   uint64                         `json:"rosterRevision"`
	Secrets          []TeamSecretMetadata           `json:"secrets"`
	Requests         []teamroster.TeamSecretRequest `json:"requests"`
	RetiredCount     int                            `json:"retiredCount"`
	PendingCleanup   int                            `json:"pendingCleanup"`
	LegacyCount      int                            `json:"legacyCount,omitempty"`
	PendingMigration int                            `json:"pendingMigration,omitempty"`
	HasProtected     bool                           `json:"hasProtected,omitempty"`
}

func (a *App) GetTeamSecrets() (TeamSecretsView, error) {
	if err := a.requireTeamModule(); err != nil {
		return TeamSecretsView{}, err
	}
	view := TeamSecretsView{Available: teamSecretMaskingReady(), Secrets: []TeamSecretMetadata{}, Requests: []teamroster.TeamSecretRequest{}}
	if !view.Available {
		return view, nil
	}
	roster, err := desktopTeamStore().Load()
	if err != nil {
		return view, err
	}
	view.RosterRevision = roster.Revision
	book, err := desktopTeamStore().TeamSecrets()
	if err != nil {
		return view, err
	}
	view.Revision = book.Revision
	view.Requests = book.Requests
	view.RetiredCount = len(book.Retired)
	view.PendingCleanup = len(book.PendingDeletion)
	view.PendingMigration = len(book.PendingMigration)
	view.HasProtected = usesTeamProtection(book)
	slots := a.teamSecretSlots()
	for _, old := range book.Retired {
		if config.TeamSecretStorage(old.Slot) == config.TeamSecretLegacy {
			view.LegacyCount++
		}
	}
	for _, sc := range book.Secrets {
		kind := config.TeamSecretStorage(sc.Slot)
		if kind == config.TeamSecretLegacy {
			view.LegacyCount++
		}
		view.Secrets = append(view.Secrets, TeamSecretMetadata{Name: sc.Name, Purpose: sc.Purpose, Agents: slices.Clone(sc.Agents), UpdatedAt: sc.UpdatedAt, Storage: kind, Expired: expiredTemporary(slots, sc.Slot)})
	}
	return view, nil
}

type SaveTeamSecretRequest struct {
	ExpectedRevision       uint64   `json:"expectedRevision"`
	ExpectedRosterRevision uint64   `json:"expectedRosterRevision"`
	RequestID              string   `json:"requestId"`
	Operation              string   `json:"operation"` // save, authorize, delete, decline, forget_retired, migrate
	Storage                string   `json:"storage,omitempty"`
	ConfirmMigration       bool     `json:"confirmMigration,omitempty"`
	Name                   string   `json:"name"`
	Purpose                string   `json:"purpose"`
	Value                  string   `json:"value"`
	Agents                 []string `json:"agents"`
	SecretRequestID        string   `json:"secretRequestId"`
	ConfirmForget          bool     `json:"confirmForget"`
}
type TeamSecretResult struct {
	Outcome string          `json:"outcome"`
	Reason  string          `json:"reason,omitempty"`
	Message string          `json:"message,omitempty"`
	View    TeamSecretsView `json:"view"`
}

type TeamSecretSeatView struct {
	AgentID string `json:"agentId"`
	GroupID string `json:"groupId"`
}

func (a *App) TeamSecretSeatForTab(tabID string) TeamSecretSeatView {
	if err := a.requireTeamModule(); err != nil {
		return TeamSecretSeatView{}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	tab := a.tabByEventSinkIDLocked(tabID)
	if tab == nil || tab.teamSeat == nil {
		return TeamSecretSeatView{}
	}
	ref := teamSeatRef(tab.teamSeat)
	return TeamSecretSeatView{AgentID: ref.Agent, GroupID: ref.Group}
}

func (a *App) SaveTeamSecret(req SaveTeamSecretRequest) (TeamSecretResult, error) {
	result := TeamSecretResult{Outcome: "rejected"}
	if err := a.requireTeamModule(); err != nil {
		return result, err
	}
	if !teamSecretMaskingReady() {
		result.Reason = "unavailable"
		result.Message = team.ErrSecretsUnavailable.Error()
		result.View, _ = a.GetTeamSecrets()
		return result, nil
	}
	err := a.withTeamWriter(func(ctx context.Context, svc *team.Service) error {
		return svc.Configure(ctx, func() error {
			return desktopTeamStore().InspectAt(ctx, req.ExpectedRosterRevision, func(roster teamroster.Roster) error {
				encoded, err := json.Marshal(req)
				if err != nil {
					return err
				}
				defer clear(encoded)
				if err := validateTeamSecretOperation(req); err != nil {
					return err
				}
				slots := a.teamSecretSlots()
				temporary := req.Storage == config.TeamSecretTemporary
				if (req.Operation == "save" && !temporary) || req.Operation == "migrate" {
					if err := a.unlockTeamSecrets(ctx, true); err != nil {
						return err
					}
				}
				var digest string
				if req.Operation == "save" {
					digest, err = slots.Vault.ValueFingerprint(encoded, temporary)
				} else {
					digest, err = slots.Fingerprint(ctx, encoded)
				}
				if err != nil {
					return err
				}
				var forgotten []secrets.Labeled
				store := desktopTeamStore()
				_, err = store.MutateTeamSecrets(ctx, req.ExpectedRevision, req.RequestID, digest, func(book *teamroster.TeamSecretBook) error {
					if req.Operation == "forget_retired" && req.ConfirmForget {
						for _, old := range book.Retired {
							if expiredTemporary(slots, old.Slot) {
								continue
							}
							value, err := slots.Read(old.Slot)
							if err != nil {
								return err
							}
							forgotten = append(forgotten, secrets.Labeled{Label: old.Name, Value: value})
						}
					}
					return applyUserTeamSecret(ctx, book, roster, slots, req, teamSecretIntentDir(store))
				})
				if err == nil {
					secrets.ForgetValues(forgotten)
					_ = a.secretMask()
				}
				// Re-read under the same lock even after an uncertain write error;
				// deleting the returned slot blindly could destroy a committed value.
				return errors.Join(err, recoverTeamSecretCreations(ctx, store, slots))
			})
		})
	})
	if err == nil {
		// The durable deletion intent survives interruption and filesystem
		// failures; cleanup never widens grants or changes a masking decision.
		_, _ = a.cleanupTeamSecretSlots(a.bootContext())
	}
	result.View, _ = a.GetTeamSecrets()
	if err != nil {
		result.Reason = teamMutationReason(err)
		result.Message = "The Team secret change was not applied. Reload metadata and review its current authorization before retrying."
		if errors.Is(err, config.ErrTeamKeyLocked) {
			result.Reason = "locked"
			result.Message = "System storage is locked or unavailable. Unlock it and retry."
		}
		if errors.Is(err, config.ErrTeamKeyInvalid) {
			result.Reason = "damaged"
			result.Message = "Credential verification failed. Check storage before retrying."
		}
		return result, nil
	}
	result.Outcome = "applied"
	a.emitTeamChanged()
	return result, nil
}
