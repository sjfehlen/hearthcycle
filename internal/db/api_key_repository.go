package db

import (
	"context"
	"errors"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
	"gorm.io/gorm"
)

// apiKeyLastUsedResolution is how stale last_used_at may get before a request
// refreshes it, so a client polling every few seconds does not write on every
// request.
const apiKeyLastUsedResolution = time.Hour

// CreateAPIKey stores a newly minted key for its owner, refusing with
// ErrAPIKeyLimitReached when the owner already holds maxKeys keys. The count and
// the insert share one transaction.
func (repo *UserRepository) CreateAPIKey(ctx context.Context, key *models.APIKey, maxKeys int) error {
	if key == nil {
		return errors.New("api key is required")
	}
	if err := requireUserOwnerID(key.UserID); err != nil {
		return err
	}
	return repo.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&models.APIKey{}).Where("user_id = ?", key.UserID).Count(&count).Error; err != nil {
			return err
		}
		if maxKeys > 0 && count >= int64(maxKeys) {
			return models.ErrAPIKeyLimitReached
		}
		key.CreatedAt = key.CreatedAt.UTC()
		return tx.Create(key).Error
	})
}

// ListAPIKeys returns the owner's keys, oldest first.
func (repo *UserRepository) ListAPIKeys(ctx context.Context, userID uint) ([]models.APIKey, error) {
	var keys []models.APIKey
	if err := repo.database.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at ASC, id ASC").
		Find(&keys).Error; err != nil {
		return nil, err
	}
	return keys, nil
}

// DeleteAPIKey revokes one key, scoped strictly to its owner, and reports
// whether a key was removed.
func (repo *UserRepository) DeleteAPIKey(ctx context.Context, userID uint, keyID uint) (bool, error) {
	result := repo.database.WithContext(ctx).
		Where("id = ? AND user_id = ?", keyID, userID).
		Delete(&models.APIKey{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// DeleteAllAPIKeys revokes every key of the owner. Idempotent.
func (repo *UserRepository) DeleteAllAPIKeys(ctx context.Context, userID uint) error {
	return deleteAllAPIKeysTx(repo.database.WithContext(ctx), userID)
}

func deleteAllAPIKeysTx(tx *gorm.DB, userID uint) error {
	return tx.Where("user_id = ?", userID).Delete(&models.APIKey{}).Error
}

// FindByAPIKeyMAC returns the key whose stored authenticator equals mac, and its
// owner. An empty mac matches nothing.
func (repo *UserRepository) FindByAPIKeyMAC(ctx context.Context, mac string) (models.User, models.APIKey, bool, error) {
	if mac == "" {
		return models.User{}, models.APIKey{}, false, nil
	}
	var key models.APIKey
	if err := repo.database.WithContext(ctx).Where("key_hash = ?", mac).First(&key).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.User{}, models.APIKey{}, false, nil
		}
		return models.User{}, models.APIKey{}, false, err
	}
	var user models.User
	if err := repo.database.WithContext(ctx).First(&user, key.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.User{}, models.APIKey{}, false, nil
		}
		return models.User{}, models.APIKey{}, false, err
	}
	return user, key, true, nil
}

// ClaimAPIKeyReveal atomically claims the one-time reveal of one key, scoped to
// its owner, and returns true iff this call consumed it.
func (repo *UserRepository) ClaimAPIKeyReveal(ctx context.Context, userID uint, keyID uint, revealedAt time.Time) (bool, error) {
	result := repo.database.WithContext(ctx).Model(&models.APIKey{}).
		Where("id = ? AND user_id = ? AND revealed_at IS NULL", keyID, userID).
		Update("revealed_at", revealedAt.UTC())
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// TouchAPIKeyLastUsed records that a key was used, at most once per
// apiKeyLastUsedResolution.
func (repo *UserRepository) TouchAPIKeyLastUsed(ctx context.Context, keyID uint, usedAt time.Time) error {
	used := usedAt.UTC()
	return repo.database.WithContext(ctx).Model(&models.APIKey{}).
		Where("id = ? AND (last_used_at IS NULL OR last_used_at < ?)", keyID, used.Add(-apiKeyLastUsedResolution)).
		Update("last_used_at", used).Error
}
