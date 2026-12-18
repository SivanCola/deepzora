package service

import (
	"context"
	"crypto/hmac"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

// The caller owns the roster revision, writer lease and secret book lock.
// All copies are read back before publishing *any* replacement references.
func migrateTeamSecrets(ctx context.Context, book *teamroster.TeamSecretBook, slots config.TeamSecretSlots, intentDir string) error {
	proposed := *book
	proposed.Secrets = slices.Clone(book.Secrets)
	proposed.Retired = slices.Clone(book.Retired)
	copies := make(map[string]string)
	replace := func(id *string) error {
		if config.TeamSecretStorage(*id) != config.TeamSecretLegacy {
			return nil
		}
		if protected, ok := copies[*id]; ok {
			*id = protected
			return nil
		}
		value, err := slots.Read(*id)
		if err != nil {
			return config.ErrTeamKeyInvalid
		}
		protected, err := slots.SaveWithIntent(ctx, value, intentDir)
		if err != nil {
			return err
		}
		proposed.PendingMigration = append(proposed.PendingMigration, teamroster.TeamSecretMigration{Legacy: *id, Protected: protected})
		copies[*id] = protected
		*id = protected
		return nil
	}
	for i := range proposed.Secrets {
		if err := replace(&proposed.Secrets[i].Slot); err != nil {
			return err
		}
	}
	for i := range proposed.Retired {
		if err := replace(&proposed.Retired[i].Slot); err != nil {
			return err
		}
	}
	if len(proposed.PendingMigration) == 0 {
		return teamroster.ErrInvalid
	}
	if err := proposed.Validate(); err != nil {
		return err
	}
	if err := verifyMigratedTeamSecrets(ctx, proposed.PendingMigration, slots, false); err != nil {
		return err
	}
	*book = proposed
	return nil
}

// Recheck the whole batch before deleting any old file. An already removed
// legacy file is expected only when resuming a published cleanup.
func verifyMigratedTeamSecrets(ctx context.Context, pairs []teamroster.TeamSecretMigration, slots config.TeamSecretSlots, resume bool) error {
	for _, pair := range pairs {
		if err := ctx.Err(); err != nil {
			return err
		}
		protected, err := slots.Read(pair.Protected)
		if err != nil {
			return err
		}
		if resume {
			if _, err = os.Lstat(filepath.Join(slots.Dir, pair.Legacy)); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		old, err := slots.Read(pair.Legacy)
		if err != nil || !hmac.Equal([]byte(old), []byte(protected)) {
			return config.ErrTeamKeyInvalid
		}
	}
	return nil
}

func expiredTemporary(slots config.TeamSecretSlots, slot string) bool {
	if config.TeamSecretStorage(slot) != config.TeamSecretTemporary {
		return false
	}
	_, err := slots.Read(slot)
	return errors.Is(err, config.ErrTeamSessionExpired)
}
