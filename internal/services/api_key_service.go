package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sjfehlen/hearthcycle/internal/models"
	"github.com/sjfehlen/hearthcycle/internal/security"
)

// Per-account API keys. A bearer credential for non-browser clients (a Home
// Assistant integration, a script) that signs in nothing and holds no session:
// each request names a key and is authorised by it alone.
//
// An owner may hold several named keys (up to MaxAPIKeysPerUser), each with a
// scope fixed at mint time, so one client can be revoked without breaking the
// others. A key is shown to the owner exactly once and only a keyed MAC of it is
// stored (security.APIKeyMAC), the same posture as the calendar feed token and
// the recovery code.
//
// Scopes are ordered, each including everything the one before it allows:
// read < period < log < manage.

const (
	// APIKeyScopeRead lets the key read the owner's cycle data and nothing else.
	APIKeyScopeRead = "read"
	// APIKeyScopePeriod is APIKeyScopeRead plus the period writes: marking or
	// removing a cycle start and setting or clearing the period flag (and its
	// flow) on a day.
	APIKeyScopePeriod = "period"
	// APIKeyScopeLog is APIKeyScopePeriod plus every other day field (symptoms,
	// mood, temperature, mucus, pregnancy tests, notes) and starting or ending a
	// pregnancy.
	APIKeyScopeLog = "log"
	// APIKeyScopeManage is APIKeyScopeLog plus the owner's notification
	// settings (the reminder and change webhooks). It can never mint, list or
	// revoke keys, change credentials, export or delete the account.
	APIKeyScopeManage = "manage"

	// MaxAPIKeysPerUser bounds how many keys one owner may hold.
	MaxAPIKeysPerUser = 20
	// MaxAPIKeyNameLength bounds a key's name, in characters.
	MaxAPIKeyNameLength = 60
	// DefaultAPIKeyName names a key minted without one.
	DefaultAPIKeyName = "API key"

	// APIKeyPrefix is the fixed, non-secret start of every key. It lets a human
	// or a secret scanner recognise a leaked key for what it is, and lets the
	// request path discard anything else without a lookup.
	APIKeyPrefix = "ovk_"

	// apiKeySecretLength is the random part in characters. Over the 32-symbol
	// alphabet below that is 200 bits, well above the 128-bit secret floor.
	apiKeySecretLength = 40
	// APIKeyLength is the total length of a well-formed key.
	APIKeyLength = len(APIKeyPrefix) + apiKeySecretLength
)

var (
	// ErrAPIKeyScopeInvalid is returned for a scope that is not one of the four.
	ErrAPIKeyScopeInvalid = errors.New("api key scope invalid")
	// ErrAPIKeyNameInvalid is returned for a name that is too long or holds
	// control characters.
	ErrAPIKeyNameInvalid = errors.New("api key name invalid")
	// ErrAPIKeyLimitReached is returned when the owner already holds
	// MaxAPIKeysPerUser keys.
	ErrAPIKeyLimitReached = errors.New("api key limit reached")
	// ErrAPIKeyNotFound is returned when revoking a key the owner does not hold.
	ErrAPIKeyNotFound = errors.New("api key not found")
	// ErrAPIKeyGenerate wraps a key-generation failure.
	ErrAPIKeyGenerate = errors.New("api key generate")
	// ErrAPIKeyPersist wraps a repository write or read failure.
	ErrAPIKeyPersist = errors.New("api key persist")
)

// apiKeyScopeRanks orders the scopes. A scope allows everything a scope of a
// lower or equal rank allows.
var apiKeyScopeRanks = map[string]int{
	APIKeyScopeRead:   1,
	APIKeyScopePeriod: 2,
	APIKeyScopeLog:    3,
	APIKeyScopeManage: 4,
}

// APIKeyScopes lists the scopes from weakest to strongest.
var APIKeyScopes = []string{APIKeyScopeRead, APIKeyScopePeriod, APIKeyScopeLog, APIKeyScopeManage}

// ParseAPIKeyScope reports whether raw names a scope, returning the canonical
// value. It accepts nothing else, so an unrecognised scope never becomes a
// default.
func ParseAPIKeyScope(raw string) (string, bool) {
	canonical := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := apiKeyScopeRanks[canonical]; !ok {
		return "", false
	}
	return canonical, true
}

// APIKeyScopeAllows reports whether a key of scope may use a route that needs
// required. An unknown value on either side allows nothing.
func APIKeyScopeAllows(scope string, required string) bool {
	have, ok := apiKeyScopeRanks[scope]
	if !ok {
		return false
	}
	need, ok := apiKeyScopeRanks[required]
	if !ok {
		return false
	}
	return have >= need
}

// NormalizeAPIKeyName trims a key name and applies the default to an empty one.
func NormalizeAPIKeyName(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" {
		return DefaultAPIKeyName, nil
	}
	if utf8.RuneCountInString(name) > MaxAPIKeyNameLength {
		return "", ErrAPIKeyNameInvalid
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return "", ErrAPIKeyNameInvalid
		}
	}
	return name, nil
}

// IsAPIKeyShape reports whether token could be an API key: the fixed prefix and
// the exact length over the key alphabet. It is a cheap filter in front of the
// MAC, not a credential check.
func IsAPIKeyShape(token string) bool {
	if len(token) != APIKeyLength || !strings.HasPrefix(token, APIKeyPrefix) {
		return false
	}
	for _, char := range token[len(APIKeyPrefix):] {
		if !strings.ContainsRune(calendarFeedAlphabet, char) {
			return false
		}
	}
	return true
}

// GenerateAPIKey mints a fresh key and the keyed authenticator to store. The
// plaintext is returned once and is not recoverable from the authenticator.
func GenerateAPIKey(secretKey []byte) (key string, mac string, err error) {
	secret, err := security.RandomString(apiKeySecretLength, calendarFeedAlphabet)
	if err != nil {
		return "", "", err // codecov:ignore -- crypto/rand failure, not reachable in tests
	}
	key = APIKeyPrefix + secret
	mac, err = security.APIKeyMAC(secretKey, key)
	if err != nil {
		return "", "", err
	}
	return key, mac, nil
}

// APIKeyRepository is the narrow persistence seam the API key lifecycle needs.
// None of it bumps auth_session_version: a key is a per-surface capability, not
// a login session.
type APIKeyRepository interface {
	CreateAPIKey(ctx context.Context, key *models.APIKey, maxKeys int) error
	ListAPIKeys(ctx context.Context, userID uint) ([]models.APIKey, error)
	DeleteAPIKey(ctx context.Context, userID uint, keyID uint) (bool, error)
	DeleteAllAPIKeys(ctx context.Context, userID uint) error
	FindByAPIKeyMAC(ctx context.Context, mac string) (models.User, models.APIKey, bool, error)
	ClaimAPIKeyReveal(ctx context.Context, userID uint, keyID uint, revealedAt time.Time) (bool, error)
	TouchAPIKeyLastUsed(ctx context.Context, keyID uint, usedAt time.Time) error
}

// APIKeyService owns the owner-driven lifecycle of the keys (mint, revoke, the
// shown-once reveal claim) and the request-time resolution of a presented key
// to its owner.
type APIKeyService struct {
	users     APIKeyRepository
	secretKey []byte
}

// NewAPIKeyService wires the service from the user repository and the
// application secret that keys the authenticator.
func NewAPIKeyService(users APIKeyRepository, secretKey []byte) *APIKeyService {
	return &APIKeyService{users: users, secretKey: secretKey}
}

// APIKeyInfo is the render-safe projection of one key. It carries no key and no
// authenticator.
type APIKeyInfo struct {
	ID         uint
	Name       string
	Scope      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

func apiKeyInfoFrom(key models.APIKey) APIKeyInfo {
	return APIKeyInfo{ID: key.ID, Name: key.Name, Scope: key.Scope, CreatedAt: key.CreatedAt, LastUsedAt: key.LastUsedAt}
}

// MintedAPIKey is a freshly minted key: its plaintext, for a single reveal, and
// its render-safe description.
type MintedAPIKey struct {
	Key  string
	Info APIKeyInfo
}

// GenerateKey mints a named key with the given scope for the owner and returns
// the plaintext for a single reveal. Other keys are untouched.
func (service *APIKeyService) GenerateKey(ctx context.Context, userID uint, name string, scope string, now time.Time) (MintedAPIKey, error) {
	canonical, ok := ParseAPIKeyScope(scope)
	if !ok {
		return MintedAPIKey{}, ErrAPIKeyScopeInvalid
	}
	normalizedName, err := NormalizeAPIKeyName(name)
	if err != nil {
		return MintedAPIKey{}, err
	}
	if userID == 0 {
		return MintedAPIKey{}, fmt.Errorf("%w: api key requires an owner id", ErrAPIKeyPersist)
	}
	key, mac, err := GenerateAPIKey(service.secretKey)
	if err != nil {
		return MintedAPIKey{}, fmt.Errorf("%w: %v", ErrAPIKeyGenerate, err)
	}
	row := models.APIKey{UserID: userID, Name: normalizedName, KeyHash: mac, Scope: canonical, CreatedAt: now.UTC()}
	if err := service.users.CreateAPIKey(ctx, &row, MaxAPIKeysPerUser); err != nil {
		if errors.Is(err, models.ErrAPIKeyLimitReached) {
			return MintedAPIKey{}, ErrAPIKeyLimitReached
		}
		return MintedAPIKey{}, fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	return MintedAPIKey{Key: key, Info: apiKeyInfoFrom(row)}, nil
}

// ListKeys returns the owner's keys, oldest first.
func (service *APIKeyService) ListKeys(ctx context.Context, userID uint) ([]APIKeyInfo, error) {
	rows, err := service.users.ListAPIKeys(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	infos := make([]APIKeyInfo, 0, len(rows))
	for _, row := range rows {
		infos = append(infos, apiKeyInfoFrom(row))
	}
	return infos, nil
}

// RevokeKey disables one of the owner's keys.
func (service *APIKeyService) RevokeKey(ctx context.Context, userID uint, keyID uint) error {
	removed, err := service.users.DeleteAPIKey(ctx, userID, keyID)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	if !removed {
		return ErrAPIKeyNotFound
	}
	return nil
}

// RevokeAllKeys disables every key of the owner. Idempotent.
func (service *APIKeyService) RevokeAllKeys(ctx context.Context, userID uint) error {
	if err := service.users.DeleteAllAPIKeys(ctx, userID); err != nil {
		return fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	return nil
}

// ClaimKeyReveal consumes the one-time reveal of one key and reports whether
// this call is the one that got it. See CalendarFeedSettingsService.ClaimFeedReveal
// for why the server-side mark, and not the cookie retraction, is what makes
// "shown once" true.
func (service *APIKeyService) ClaimKeyReveal(ctx context.Context, userID uint, keyID uint, revealedAt time.Time) (bool, error) {
	if userID == 0 || keyID == 0 {
		return false, fmt.Errorf("%w: api key reveal requires an owner and a key", ErrAPIKeyPersist)
	}
	claimed, err := service.users.ClaimAPIKeyReveal(ctx, userID, keyID, revealedAt)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	return claimed, nil
}

// ResolveKey maps a presented key to its owner and key record. ok is false for
// every refusal — a malformed key, an unknown key, a revoked key — and the three
// are indistinguishable to the caller. A storage fault is returned as an error
// and is never read as a refusal. A successful resolution refreshes the key's
// last-used time, best effort.
func (service *APIKeyService) ResolveKey(ctx context.Context, presented string, now time.Time) (user models.User, key APIKeyInfo, ok bool, err error) {
	if !IsAPIKeyShape(presented) {
		return models.User{}, APIKeyInfo{}, false, nil
	}
	mac, err := security.APIKeyMAC(service.secretKey, presented)
	if err != nil {
		return models.User{}, APIKeyInfo{}, false, err
	}
	found, row, exists, err := service.users.FindByAPIKeyMAC(ctx, mac)
	if err != nil {
		return models.User{}, APIKeyInfo{}, false, fmt.Errorf("%w: %v", ErrAPIKeyPersist, err)
	}
	// The lookup is by the authenticator, so a hit already proves a match. The
	// constant-time compare is kept as the decision so that a repository that
	// returned the wrong row can never authenticate a request.
	if !exists || !security.VerifyAPIKeyMAC(service.secretKey, presented, row.KeyHash) {
		return models.User{}, APIKeyInfo{}, false, nil
	}
	scope, valid := ParseAPIKeyScope(row.Scope)
	if !valid {
		return models.User{}, APIKeyInfo{}, false, nil
	}
	row.Scope = scope
	_ = service.users.TouchAPIKeyLastUsed(ctx, row.ID, now)
	return found, apiKeyInfoFrom(row), true, nil
}
