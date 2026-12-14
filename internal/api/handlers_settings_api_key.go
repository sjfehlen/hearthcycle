package api

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

// API key — settings lifecycle and one-time reveal.
//
// Three OwnerOnly, CSRF-protected endpoints manage the owner's keys:
//   - POST   /api/v1/users/current/api-key     → GenerateAPIKey (mint a named key)
//   - DELETE /api/v1/users/current/api-key     → RevokeAPIKey (revoke every key)
//   - DELETE /api/v1/users/current/api-key/:id → RevokeAPIKeyByID (revoke one)
//
// Neither is reachable with an API key (middleware_api_key.go lists the only
// routes a key may use), so a leaked key cannot mint, replace or revoke keys.
//
// SECRET HANDLING mirrors the calendar feed. Generate NEVER returns the key in
// a JSON or HTML body or a redirect query: it seals the key into a one-time
// cookie and redirects to a dedicated reveal page that shows it exactly once,
// the once-ness decided by users.api_key_revealed_at (migration 042) and not by
// the cookie retraction (per key since migration 044: api_keys.revealed_at).
// Revoke carries no secret. Nothing here logs the key.

var (
	apiKeyGenerateMutation  = accountMutationKind{action: "settings.api_key_generate", target: "api_key"}
	apiKeyRevokeMutation    = accountMutationKind{action: "settings.api_key_revoke", target: "api_key"}
	apiKeyRevokeOneMutation = accountMutationKind{action: "settings.api_key_revoke_one", target: "api_key"}
)

// apiKeyRevealEgress tags the one-time reveal of the key. The key is a standing
// capability over the owner's cycle data, so the audited moment is the one where
// it reaches a person; the key never enters the line.
var apiKeyRevealEgress = healthEgressKind{action: "settings.api_key_reveal", target: "api_key"}

// apiKeyRevealPath is the dedicated one-time reveal page.
const apiKeyRevealPath = "/settings/api-key" // #nosec G101 -- URL path of the reveal page, not a credential.

const (
	apiKeyRevealCookieName = "ovumcy_api_key" // #nosec G101 -- cookie name contains "key" but is not a secret.
	apiKeyRevealCookieTTL  = 20 * time.Minute
)

var apiKeyRevealCookieSpec = sealedCookieSpec{name: apiKeyRevealCookieName, path: "/"}

type apiKeyInput struct {
	Name  string `json:"name" form:"name"`
	Scope string `json:"scope" form:"scope"`
}

type apiKeyRevealPayload struct {
	UserID    uint      `json:"uid"`
	KeyID     uint      `json:"kid"`
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	Scope     string    `json:"scope"`
	ExpiresAt time.Time `json:"expires_at"`
}

type apiKeyRevealState struct {
	KeyID uint
	Key   string
	Name  string
	Scope string
}

func settingsAPIKeyUpdateErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusInternalServerError, APIErrorCategoryInternal, "failed to update api key")
}

func settingsAPIKeyInvalidScopeErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "invalid api key scope")
}

func settingsAPIKeyInvalidNameErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "invalid api key name")
}

func settingsAPIKeyLimitErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusConflict, APIErrorCategoryConflict, "api key limit reached")
}

func settingsAPIKeyNotFoundErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusNotFound, APIErrorCategoryNotFound, "api key not found")
}

// GenerateAPIKey mints a named key with the chosen scope, leaving the owner's
// other keys alone, seals it for a single reveal and redirects to the reveal
// page.
func (handler *Handler) GenerateAPIKey(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failAccountMutation(c, apiKeyGenerateMutation, unauthorizedErrorSpec())
	}

	var input apiKeyInput
	if err := bindRequestBody(c, &input); err != nil {
		return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyInvalidScopeErrorSpec())
	}

	minted, err := handler.apiKeyService.GenerateKey(c.Context(), user.ID, input.Name, input.Scope, handler.clockNow())
	if err != nil {
		switch {
		case errors.Is(err, services.ErrAPIKeyScopeInvalid):
			return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyInvalidScopeErrorSpec())
		case errors.Is(err, services.ErrAPIKeyNameInvalid):
			return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyInvalidNameErrorSpec())
		case errors.Is(err, services.ErrAPIKeyLimitReached):
			return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyLimitErrorSpec())
		}
		return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyUpdateErrorSpec())
	}
	if err := handler.setAPIKeyRevealCookie(c, user.ID, minted); err != nil {
		return handler.failAccountMutation(c, apiKeyGenerateMutation, settingsAPIKeyUpdateErrorSpec())
	}

	handler.logAccountMutationSuccess(c, apiKeyGenerateMutation, securityEventField("scope", minted.Info.Scope))

	if acceptsJSON(c) {
		// JSON clients are told where the one-time reveal is, never handed the key.
		return c.JSON(fiber.Map{
			"ok":        true,
			"id":        minted.Info.ID,
			"name":      minted.Info.Name,
			"scope":     minted.Info.Scope,
			"next_step": "api_key_reveal",
			"next_path": apiKeyRevealPath,
		})
	}
	return redirectToPath(c, apiKeyRevealPath)
}

// RevokeAPIKey turns every key of the owner off. It carries no secret.
func (handler *Handler) RevokeAPIKey(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failAccountMutation(c, apiKeyRevokeMutation, unauthorizedErrorSpec())
	}
	if err := handler.apiKeyService.RevokeAllKeys(c.Context(), user.ID); err != nil {
		return handler.failAccountMutation(c, apiKeyRevokeMutation, settingsAPIKeyUpdateErrorSpec())
	}
	handler.logAccountMutationSuccess(c, apiKeyRevokeMutation)

	const status = "api_key_revoked"
	if acceptsJSON(c) {
		return c.JSON(fiber.Map{"ok": true, "status": status})
	}
	handler.setFlashCookie(c, FlashPayload{SettingsSuccess: status})
	return redirectOrJSON(c, "/settings")
}

// RevokeAPIKeyByID turns one of the owner's keys off. A key the owner does not
// hold is a 404, whoever holds it.
func (handler *Handler) RevokeAPIKeyByID(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failAccountMutation(c, apiKeyRevokeOneMutation, unauthorizedErrorSpec())
	}
	keyID, err := strconv.ParseUint(strings.TrimSpace(c.Params("id")), 10, 32)
	if err != nil || keyID == 0 {
		return handler.failAccountMutation(c, apiKeyRevokeOneMutation, settingsAPIKeyNotFoundErrorSpec())
	}
	if err := handler.apiKeyService.RevokeKey(c.Context(), user.ID, uint(keyID)); err != nil {
		if errors.Is(err, services.ErrAPIKeyNotFound) {
			return handler.failAccountMutation(c, apiKeyRevokeOneMutation, settingsAPIKeyNotFoundErrorSpec())
		}
		return handler.failAccountMutation(c, apiKeyRevokeOneMutation, settingsAPIKeyUpdateErrorSpec())
	}
	handler.logAccountMutationSuccess(c, apiKeyRevokeOneMutation)

	const status = "api_key_revoked"
	if acceptsJSON(c) {
		return c.JSON(fiber.Map{"ok": true, "status": status})
	}
	handler.setFlashCookie(c, FlashPayload{SettingsSuccess: status})
	return redirectOrJSON(c, "/settings")
}

// ShowAPIKeyRevealPage renders the key exactly once: it reads the sealed
// cookie, CLAIMS the owner's reveal mark, clears the cookie and shows the key. A
// refresh, a later visit or a replay of the sealed value finds the mark already
// claimed and redirects back to /settings.
func (handler *Handler) ShowAPIKeyRevealPage(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/login")
	}

	state := handler.readAPIKeyRevealState(c, user.ID)
	if state.Key == "" {
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings")
	}

	claimed, err := handler.apiKeyService.ClaimKeyReveal(c.Context(), user.ID, state.KeyID, time.Now())
	if err != nil || !claimed {
		if err != nil {
			handler.logEgressFailure(c, apiKeyRevealEgress, "reveal_claim_failed") // codecov:ignore -- the claim errors only on a storage fault, which AuthRequired's own user load reaches first
		} else {
			handler.logEgressDenied(c, apiKeyRevealEgress, "reveal_already_claimed")
		}
		handler.clearAPIKeyRevealCookie(c)
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings")
	}
	handler.clearAPIKeyRevealCookie(c)
	handler.logEgressSuccess(c, apiKeyRevealEgress)

	return handler.render(c, "api_key_reveal", fiber.Map{
		"Title":          localizedPageTitle(currentMessages(c), "meta.title.api_key", "HearthCycle | API key"),
		"APIKey":         state.Key,
		"APIKeyName":     state.Name,
		"APIKeyScope":    state.Scope,
		"HideNavigation": true,
	})
}

// refuseAPIKeyRevealRequest is the first-party guard's exit for
// GET /settings/api-key, and deliberately does not clear the reveal cookie, for
// the reason refuseCalendarFeedRevealRequest gives.
func (handler *Handler) refuseAPIKeyRevealRequest(c fiber.Ctx, reason string) error {
	if strings.TrimSpace(c.Cookies(apiKeyRevealCookieName)) != "" {
		handler.logEgressDenied(c, apiKeyRevealEgress, reason)
	}
	return c.Redirect().Status(fiber.StatusSeeOther).To("/settings")
}

func (handler *Handler) setAPIKeyRevealCookie(c fiber.Ctx, userID uint, minted services.MintedAPIKey) error {
	if userID == 0 || minted.Info.ID == 0 {
		handler.clearAPIKeyRevealCookie(c)
		return errors.New("api key reveal requires an owner id and a key id")
	}
	if strings.TrimSpace(minted.Key) == "" {
		handler.clearAPIKeyRevealCookie(c)
		return errors.New("api key is required")
	}
	expiresAt := time.Now().Add(apiKeyRevealCookieTTL)
	serialized, err := json.Marshal(apiKeyRevealPayload{UserID: userID, KeyID: minted.Info.ID, Key: minted.Key, Name: minted.Info.Name, Scope: minted.Info.Scope, ExpiresAt: expiresAt})
	if err != nil {
		return err // codecov:ignore -- json.Marshal of a fixed struct does not fail
	}
	return handler.writeSealedCookie(c, apiKeyRevealCookieSpec, serialized, expiresAt)
}

// readAPIKeyRevealState opens the sealed cookie and returns the key, or an empty
// state when it is absent, malformed, scoped to another owner or past the expiry
// it carries. It does not decide single use — the caller claims the mark.
func (handler *Handler) readAPIKeyRevealState(c fiber.Ctx, userID uint) apiKeyRevealState {
	raw := strings.TrimSpace(c.Cookies(apiKeyRevealCookieName))
	if raw == "" {
		return apiKeyRevealState{}
	}
	decoded, err := handler.openCookieValue(apiKeyRevealCookieName, raw)
	if err != nil {
		handler.clearAPIKeyRevealCookie(c)
		return apiKeyRevealState{}
	}
	payload := apiKeyRevealPayload{}
	if err := json.Unmarshal(decoded, &payload); err != nil ||
		strings.TrimSpace(payload.Key) == "" ||
		payload.KeyID == 0 ||
		!sealedPayloadBelongsToSession(payload.UserID, userID) ||
		time.Now().After(payload.ExpiresAt) {
		handler.clearAPIKeyRevealCookie(c)
		return apiKeyRevealState{}
	}
	return apiKeyRevealState{KeyID: payload.KeyID, Key: strings.TrimSpace(payload.Key), Name: payload.Name, Scope: payload.Scope}
}

func (handler *Handler) clearAPIKeyRevealCookie(c fiber.Ctx) {
	handler.clearSealedCookie(c, apiKeyRevealCookieSpec)
}
