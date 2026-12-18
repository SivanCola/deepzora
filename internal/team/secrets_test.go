package team

import (
	"context"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/teamroster"
	"errors"
	"testing"
	"time"
)

func TestTeamSecretCommandAuthorizationReloadsEveryCallAndNeverGrantsNewMembers(t *testing.T) {
	h := newHarness(t, "Chief", "Ada", "Ben")
	slots := config.TeamSecretSlots{Dir: t.TempDir()}
	h.svc.secretSlots = func(_ context.Context, id string) (string, error) { return slots.Read(id) }
	h.svc.secretsReady = func() bool { return true }
	slot := writeLegacySlot(t, slots.Dir, "private-secret-value")
	book, err := h.svc.store.MutateTeamSecrets(t.Context(), 0, "save-test-secret", "digest", func(book *teamroster.TeamSecretBook) error {
		book.Secrets = append(book.Secrets, teamroster.TeamSecret{Name: "DEPLOY", Slot: slot, Agents: []string{h.id("Ada")}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ada := Seat{Service: h.svc, Ref: SeatRef{Agent: h.id("Ada")}}
	got, err := ada.CommandSecretEnvironment(t.Context(), "bash", "/bin/bash", `curl -H "$DEEPZORA_SECRET_DEPLOY"`)
	if err != nil || len(got) != 1 || got[0] != "DEEPZORA_SECRET_DEPLOY=private-secret-value" {
		t.Fatalf("explicit authorization: %v %v", got, err)
	}
	ben := Seat{Service: h.svc, Ref: SeatRef{Agent: h.id("Ben")}}
	if _, err := ben.CommandSecretEnvironment(t.Context(), "bash", "/bin/bash", `echo "$DEEPZORA_SECRET_DEPLOY"`); err == nil {
		t.Fatal("new member inherited secret")
	}
	_, err = h.svc.store.MutateTeamSecrets(t.Context(), book.Revision, "revoke-test-secret", "digest2", func(book *teamroster.TeamSecretBook) error {
		book.Retire(book.Secrets[0], time.Now())
		book.Secrets = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ada.CommandSecretEnvironment(t.Context(), "bash", "/bin/bash", `echo "$DEEPZORA_SECRET_DEPLOY"`); err == nil {
		t.Fatal("revocation used stale authorization")
	}
	h.svc.secretsReady = func() bool { return false }
	if _, err := ada.CommandSecretEnvironment(context.Background(), "bash", "/bin/bash", `echo "$DEEPZORA_SECRET_DEPLOY"`); !errors.Is(err, ErrSecretsUnavailable) {
		t.Fatalf("unmasked secret feature opened: %v", err)
	}
}

func TestTeamSecretRevokedDuringNativeUnlockIsNotHandedToCommand(t *testing.T) {
	h := newHarness(t, "Chief", "Ada")
	id := h.id("Ada")
	_, err := h.svc.store.MutateTeamSecrets(t.Context(), 0, "initial-grant", "digest", func(book *teamroster.TeamSecretBook) error {
		book.Secrets = []teamroster.TeamSecret{{Name: "DEPLOY", Slot: "fixture", Agents: []string{id}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.svc.secretsReady = func() bool { return true }
	h.svc.secretSlots = func(ctx context.Context, _ string) (string, error) {
		_, err := h.svc.store.MutateTeamSecrets(ctx, 1, "revoke-during-unlock", "digest2", func(book *teamroster.TeamSecretBook) error {
			book.Secrets[0].Agents = []string{}
			return nil
		})
		return "private-secret-value", err
	}
	seat := Seat{Service: h.svc, Ref: SeatRef{Agent: id}}
	result, err := seat.CommandSecretEnvironment(t.Context(), "bash", "/bin/bash", `echo "$DEEPZORA_SECRET_DEPLOY"`)
	if !errors.Is(err, teamroster.ErrConflict) || len(result) != 0 {
		t.Fatal("revoked command credentials were released")
	}
}
