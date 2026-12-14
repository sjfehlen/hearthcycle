package models

import (
	"errors"
	"time"
)

// APIKey is one named API key of an owner (migration 044). KeyHash is the keyed
// MAC of the key (security.APIKeyMAC); the key itself is never stored. Scope is
// fixed when the key is minted. RevealedAt is the shown-once consumption mark of
// the reveal page, and LastUsedAt is refreshed at most hourly by the request path.
type APIKey struct {
	ID         uint       `gorm:"primaryKey"`
	UserID     uint       `gorm:"column:user_id;not null"`
	Name       string     `gorm:"column:name;not null"`
	KeyHash    string     `gorm:"column:key_hash;not null"`
	Scope      string     `gorm:"column:scope;not null"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	RevealedAt *time.Time `gorm:"column:revealed_at"`
	LastUsedAt *time.Time `gorm:"column:last_used_at"`
}

// TableName pins the table migration 044 created.
func (APIKey) TableName() string { return "api_keys" }

// DayTombstone records that an owner's day was deleted (migration 044), so the
// change feed can report deletions. A day written again later is reported as a
// change, which supersedes its tombstone.
type DayTombstone struct {
	UserID    uint      `gorm:"column:user_id;primaryKey"`
	Date      time.Time `gorm:"column:date;type:date;primaryKey"`
	DeletedAt time.Time `gorm:"column:deleted_at;not null"`
}

// TableName pins the table migration 044 created.
func (DayTombstone) TableName() string { return "day_tombstones" }

// ErrAPIKeyLimitReached is returned by the repository when an owner already
// holds the most keys the caller allows.
var ErrAPIKeyLimitReached = errors.New("api key limit reached")
