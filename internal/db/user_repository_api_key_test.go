package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
)

// API key storage (migration 044: api_keys). The repository stores only the
// keyed authenticator of each key, hands a key and its owner back by it, keeps a
// shown-once reveal mark per key, and drops every key together with every other
// bearer credential on a compromise.

func saveAPIKeyForTest(t *testing.T, repo *UserRepository, userID uint, mac string, scope string) models.APIKey {
	t.Helper()
	key := models.APIKey{UserID: userID, Name: "key " + mac, KeyHash: mac, Scope: scope, CreatedAt: time.Now()}
	if err := repo.CreateAPIKey(context.Background(), &key, 20); err != nil {
		t.Fatalf("CreateAPIKey(%s): %v", mac, err)
	}
	return key
}

func TestAPIKeyLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := openRevealMarkRepoForTest(t)
	user := createUserForRevealMarkTest(t, repo, "api-key-lifecycle@example.com")
	now := time.Now().UTC().Truncate(time.Second)

	first := saveAPIKeyForTest(t, repo, user.ID, "mac-one", "read")
	second := saveAPIKeyForTest(t, repo, user.ID, "mac-two", "period")

	found, key, ok, err := repo.FindByAPIKeyMAC(ctx, "mac-one")
	if err != nil || !ok || found.ID != user.ID || key.ID != first.ID || key.Scope != "read" {
		t.Fatalf("FindByAPIKeyMAC = %+v %+v ok=%v err=%v, want the owner and the read key", found, key, ok, err)
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, "mac-other"); ok {
		t.Fatal("an unknown authenticator matched a key")
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, ""); ok {
		t.Fatal("the empty authenticator matched a key")
	}

	keys, err := repo.ListAPIKeys(ctx, user.ID)
	if err != nil || len(keys) != 2 {
		t.Fatalf("ListAPIKeys = %d keys err=%v, want 2: minting a key must not replace another", len(keys), err)
	}

	// The reveal is single use per key, and each key has its own.
	if claimed, err := repo.ClaimAPIKeyReveal(ctx, user.ID, first.ID, now); err != nil || !claimed {
		t.Fatalf("first claim = %v err=%v, want true", claimed, err)
	}
	if claimed, _ := repo.ClaimAPIKeyReveal(ctx, user.ID, first.ID, now); claimed {
		t.Fatal("a second claim of the same reveal succeeded")
	}
	if claimed, err := repo.ClaimAPIKeyReveal(ctx, user.ID, second.ID, now); err != nil || !claimed {
		t.Fatalf("claim of the other key = %v err=%v, want true", claimed, err)
	}

	// Revoking one key leaves the other working.
	if removed, err := repo.DeleteAPIKey(ctx, user.ID, first.ID); err != nil || !removed {
		t.Fatalf("DeleteAPIKey = %v err=%v, want true", removed, err)
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, "mac-one"); ok {
		t.Fatal("a revoked key still authenticates")
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, "mac-two"); !ok {
		t.Fatal("revoking one key revoked the other")
	}

	if err := repo.DeleteAllAPIKeys(ctx, user.ID); err != nil {
		t.Fatalf("DeleteAllAPIKeys: %v", err)
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, "mac-two"); ok {
		t.Fatal("a key survived revoke-all")
	}
	if err := repo.DeleteAllAPIKeys(ctx, user.ID); err != nil {
		t.Fatalf("DeleteAllAPIKeys is not idempotent: %v", err)
	}
}

func TestAPIKeyLimitAndLastUsed(t *testing.T) {
	ctx := context.Background()
	repo := openRevealMarkRepoForTest(t)
	user := createUserForRevealMarkTest(t, repo, "api-key-limit@example.com")

	for _, mac := range []string{"mac-a", "mac-b"} {
		key := models.APIKey{UserID: user.ID, Name: mac, KeyHash: mac, Scope: "read", CreatedAt: time.Now()}
		if err := repo.CreateAPIKey(ctx, &key, 2); err != nil {
			t.Fatalf("CreateAPIKey(%s): %v", mac, err)
		}
	}
	over := models.APIKey{UserID: user.ID, Name: "over", KeyHash: "mac-c", Scope: "read", CreatedAt: time.Now()}
	if err := repo.CreateAPIKey(ctx, &over, 2); !errors.Is(err, models.ErrAPIKeyLimitReached) {
		t.Fatalf("CreateAPIKey past the limit = %v, want ErrAPIKeyLimitReached", err)
	}

	_, key, _, _ := repo.FindByAPIKeyMAC(ctx, "mac-a")
	used := time.Now().UTC().Truncate(time.Second)
	if err := repo.TouchAPIKeyLastUsed(ctx, key.ID, used); err != nil {
		t.Fatalf("TouchAPIKeyLastUsed: %v", err)
	}
	if err := repo.TouchAPIKeyLastUsed(ctx, key.ID, used.Add(time.Minute)); err != nil {
		t.Fatalf("TouchAPIKeyLastUsed (again): %v", err)
	}
	_, key, _, _ = repo.FindByAPIKeyMAC(ctx, "mac-a")
	if key.LastUsedAt == nil || !key.LastUsedAt.UTC().Equal(used) {
		t.Fatalf("LastUsedAt = %v, want %v: a use within the hour must not rewrite it", key.LastUsedAt, used)
	}
}

func TestAPIKeyIsScopedToItsOwner(t *testing.T) {
	ctx := context.Background()
	repo := openRevealMarkRepoForTest(t)
	first := createUserForRevealMarkTest(t, repo, "api-key-first@example.com")
	second := createUserForRevealMarkTest(t, repo, "api-key-second@example.com")

	key := saveAPIKeyForTest(t, repo, first.ID, "mac-first", "read")
	if err := repo.DeleteAllAPIKeys(ctx, second.ID); err != nil {
		t.Fatalf("DeleteAllAPIKeys on another owner: %v", err)
	}
	if removed, _ := repo.DeleteAPIKey(ctx, second.ID, key.ID); removed {
		t.Fatal("another owner revoked this key by id")
	}
	if claimed, _ := repo.ClaimAPIKeyReveal(ctx, second.ID, key.ID, time.Now()); claimed {
		t.Fatal("another owner claimed this key's reveal")
	}
	if _, _, ok, _ := repo.FindByAPIKeyMAC(ctx, "mac-first"); !ok {
		t.Fatal("another owner's revoke reached this key")
	}
	zero := models.APIKey{UserID: 0, Name: "zero", KeyHash: "mac-zero", Scope: "read"}
	if err := repo.CreateAPIKey(ctx, &zero, 20); err == nil {
		t.Fatal("CreateAPIKey accepted a zero owner id")
	}
}

// TestEveryCompromiseWriteRevokesTheAPIKey holds the revocation arms: each write
// that already clears the calendar feed token on a compromise, plus the data
// wipe, must leave no working key behind.
func TestEveryCompromiseWriteRevokesTheAPIKey(t *testing.T) {
	ctx := context.Background()

	arm := func(t *testing.T, email string) (*UserRepository, uint) {
		t.Helper()
		repo := openRevealMarkRepoForTest(t)
		user := createUserForRevealMarkTest(t, repo, email)
		saveAPIKeyForTest(t, repo, user.ID, "mac-a-"+email, "period")
		saveAPIKeyForTest(t, repo, user.ID, "mac-b-"+email, "read")
		return repo, user.ID
	}
	revoked := func(t *testing.T, repo *UserRepository, userID uint, what string) {
		t.Helper()
		keys, err := repo.ListAPIKeys(ctx, userID)
		if err != nil {
			t.Fatalf("ListAPIKeys: %v", err)
		}
		if len(keys) != 0 {
			t.Fatalf("%s left %d API keys standing", what, len(keys))
		}
	}

	t.Run("UpdateRecoveryCodeHashAndRevokeSessions", func(t *testing.T) {
		repo, userID := arm(t, "api-key-recovery-rotate@example.com")
		version := storedSessionVersionForTest(t, repo, userID)
		if err := repo.UpdateRecoveryCodeHashAndRevokeSessions(ctx, userID, version, "new-recovery-hash", nil); err != nil {
			t.Fatalf("UpdateRecoveryCodeHashAndRevokeSessions: %v", err)
		}
		revoked(t, repo, userID, "a recovery-code rotation")
	})

	t.Run("ForceResetPasswordAndRevokeSessions", func(t *testing.T) {
		repo, userID := arm(t, "api-key-force-reset@example.com")
		if err := repo.ForceResetPasswordAndRevokeSessions(ctx, userID, "new-password-hash"); err != nil {
			t.Fatalf("ForceResetPasswordAndRevokeSessions: %v", err)
		}
		revoked(t, repo, userID, "the operator-forced reset")
	})

	t.Run("UpdatePasswordRecoveryCodeAndRevokeSessionsCAS", func(t *testing.T) {
		repo, userID := arm(t, "api-key-recovery-cas@example.com")
		user, err := repo.FindByID(ctx, userID)
		if err != nil {
			t.Fatalf("reload user: %v", err)
		}
		version := storedSessionVersionForTest(t, repo, userID)
		if err := repo.UpdatePasswordRecoveryCodeAndRevokeSessionsCAS(ctx, userID, user.PasswordHash, version, "new-password-hash", "new-recovery-hash", nil); err != nil {
			t.Fatalf("UpdatePasswordRecoveryCodeAndRevokeSessionsCAS: %v", err)
		}
		revoked(t, repo, userID, "the recovery-code password reset")
	})

	t.Run("ClearAllDataAndResetSettings", func(t *testing.T) {
		repo, userID := arm(t, "api-key-clear-data@example.com")
		version := storedSessionVersionForTest(t, repo, userID)
		if err := repo.ClearAllDataAndResetSettings(ctx, userID, version); err != nil {
			t.Fatalf("ClearAllDataAndResetSettings: %v", err)
		}
		revoked(t, repo, userID, "the clear-data wipe")
		user, err := repo.FindByID(ctx, userID)
		if err != nil {
			t.Fatalf("reload user: %v", err)
		}
		if user.DataResetAt == nil {
			t.Fatal("the wipe did not record data_reset_at, so a change-feed client would never resynchronise")
		}
	})
}
