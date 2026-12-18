package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

func applyUserTeamSecret(ctx context.Context, book *teamroster.TeamSecretBook, roster teamroster.Roster, slots config.TeamSecretSlots, req SaveTeamSecretRequest, intentDir string) error {
	if err := validateTeamSecretOperation(req); err != nil {
		return err
	}
	if req.Operation == "migrate" {
		return migrateTeamSecrets(ctx, book, slots, intentDir)
	}
	if req.Operation == "forget_retired" {
		if !req.ConfirmForget {
			return errors.New("forgetting retired secret values needs independent confirmation")
		}
		for _, old := range book.Retired {
			if !slices.ContainsFunc(book.Secrets, func(sc teamroster.TeamSecret) bool { return sc.Slot == old.Slot }) && !slices.Contains(book.PendingDeletion, old.Slot) {
				book.PendingDeletion = append(book.PendingDeletion, old.Slot)
			}
		}
		book.Retired = []teamroster.RetiredTeamSecret{}
		return nil
	}
	if req.Name == "" || teamroster.NormalizeSecretName(req.Name) != req.Name {
		return teamroster.ErrInvalid
	}
	i := slices.IndexFunc(book.Secrets, func(sc teamroster.TeamSecret) bool { return sc.Name == req.Name })
	now := time.Now().UTC()
	switch req.Operation {
	case "decline":
		index := slices.IndexFunc(book.Requests, func(q teamroster.TeamSecretRequest) bool { return q.ID == req.SecretRequestID && q.Name == req.Name })
		if index < 0 {
			return teamroster.ErrInvalid
		}
		book.Requests = slices.Delete(book.Requests, index, index+1)
		return nil
	case "delete":
		if i < 0 {
			return teamroster.ErrUnknownSecret
		}
		book.Retire(book.Secrets[i], now)
		book.Secrets = slices.Delete(book.Secrets, i, i+1)
		return nil
	case "save", "authorize":
		return putTeamSecret(ctx, book, roster, slots, req, intentDir, i, now)
	default:
		return teamroster.ErrInvalid
	}
}

func validateTeamSecretOperation(req SaveTeamSecretRequest) error {
	if len(req.RequestID) < 8 || len(req.RequestID) > 128 {
		return teamroster.ErrInvalid
	}
	if req.Operation != "save" && (req.Value != "" || req.Storage != "") {
		return teamroster.ErrInvalid
	}
	switch req.Operation {
	case "save":
		if req.Storage != "" && req.Storage != config.TeamSecretProtected && req.Storage != config.TeamSecretTemporary {
			return teamroster.ErrInvalid
		}
	case "migrate":
		if !req.ConfirmMigration || req.Name != "" || len(req.Agents) != 0 || req.SecretRequestID != "" {
			return teamroster.ErrInvalid
		}
	case "authorize", "delete", "decline", "forget_retired":
	default:
		return teamroster.ErrInvalid
	}
	return nil
}

func putTeamSecret(ctx context.Context, book *teamroster.TeamSecretBook, roster teamroster.Roster, slots config.TeamSecretSlots, req SaveTeamSecretRequest, intentDir string, i int, now time.Time) error {
	proposed := *book
	proposed.Secrets = slices.Clone(book.Secrets)
	proposed.Retired = slices.Clone(book.Retired)
	proposed.Requests = slices.Clone(book.Requests)
	agents := slices.Clone(req.Agents)
	if agents == nil {
		agents = []string{}
	}
	for _, id := range agents {
		if _, ok := roster.Agent(id); !ok {
			return teamroster.ErrUnknownAgent
		}
	}
	if req.SecretRequestID != "" {
		requestIndex := slices.IndexFunc(book.Requests, func(q teamroster.TeamSecretRequest) bool { return q.ID == req.SecretRequestID && q.Name == req.Name })
		if requestIndex < 0 {
			return teamroster.ErrInvalid
		}
	}
	sc := teamroster.TeamSecret{Name: req.Name, Purpose: req.Purpose, Agents: agents, UpdatedAt: now}
	if req.Operation == "authorize" {
		if i < 0 || req.Value != "" || expiredTemporary(slots, book.Secrets[i].Slot) {
			return teamroster.ErrInvalid
		}
		sc.Slot = book.Secrets[i].Slot
	} else {
		sc.Slot = "pending"
		if i >= 0 {
			proposed.Retire(book.Secrets[i], now)
		}
	}
	if i < 0 {
		i = len(proposed.Secrets)
		proposed.Secrets = append(proposed.Secrets, sc)
	} else {
		proposed.Secrets[i] = sc
	}
	proposed.Requests = slices.DeleteFunc(proposed.Requests, func(q teamroster.TeamSecretRequest) bool { return q.ID == req.SecretRequestID })
	if err := proposed.Validate(); err != nil {
		return err
	}
	if req.Operation == "save" {
		save := slots.SaveWithIntent
		if req.Storage == config.TeamSecretTemporary {
			save = slots.SaveTemporaryWithIntent
		}
		slot, err := save(ctx, req.Value, intentDir)
		if err != nil {
			return err
		}
		proposed.Secrets[i].Slot = slot
	}
	*book = proposed
	return nil
}
