package service

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

func (a *App) cleanupTeamSecretSlots(ctx context.Context) (bool, error) {
	var changed bool
	err := a.withTeamWriter(func(_ context.Context, svc *team.Service) error {
		return svc.Configure(ctx, func() error {
			var err error
			changed, err = cleanupRetiredTeamSecretSlots(ctx, desktopTeamStore(), a.teamSecretSlots(), fileutil.SyncParentDir)
			return err
		})
	})
	return changed, err
}

// The caller holds the Team writer lease and configuration admission. Persist
// the forget decision before deleting any value: atomic publication otherwise
// treats post-rename directory sync as best effort, which is insufficient for
// a destructive follow-up. A failed sync leaves all slots and intents intact.
func cleanupRetiredTeamSecretSlots(ctx context.Context, store teamroster.Store, slots config.TeamSecretSlots, syncMetadata func(string) error) (bool, error) {
	book, err := store.TeamSecrets()
	if err != nil {
		return false, err
	}
	expiredSecret := func(sc teamroster.TeamSecret) bool { return expiredTemporary(slots, sc.Slot) }
	expiredOld := func(sc teamroster.RetiredTeamSecret) bool { return expiredTemporary(slots, sc.Slot) }
	expired := slices.ContainsFunc(book.Secrets, expiredSecret) || slices.ContainsFunc(book.Retired, expiredOld)
	if !expired && len(book.PendingDeletion) == 0 && len(book.PendingMigration) == 0 {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := syncMetadata(filepath.Join(store.Dir, teamroster.SecretFile)); err != nil {
		return false, err
	}
	if err := verifyMigratedTeamSecrets(ctx, book.PendingMigration, slots, true); err != nil {
		return false, err
	}
	for _, pair := range book.PendingMigration {
		if err := slots.Remove(pair.Legacy); err != nil {
			return false, err
		}
	}
	for _, slot := range book.PendingDeletion {
		if err := slots.Remove(slot); err != nil {
			return false, err
		}
	}
	_, err = store.MutateTeamSecrets(ctx, book.Revision, fmt.Sprintf("cleanup-retired-%d", book.Revision), "retired-slot-cleanup", func(current *teamroster.TeamSecretBook) error {
		current.PendingDeletion = nil
		current.PendingMigration = nil
		current.Secrets = slices.DeleteFunc(current.Secrets, expiredSecret)
		current.Retired = slices.DeleteFunc(current.Retired, expiredOld)
		return nil
	})
	return err == nil, err
}
