package api

import (
	"context"
	"errors"
	"github.com/sjfehlen/hearthcycle/internal/httpx"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

// HearthCycle API additions for non-browser clients: who a key is, what changed
// since a client last looked, removing a cycle start, and the change webhook.

var (
	cycleStartUnmarkMutation    = healthMutationKind{action: "health.cycle_start_unmark", target: "cycle_start"}
	periodEndMarkMutation       = healthMutationKind{action: "health.period_end_mark", target: "period_end"}
	periodEndUnmarkMutation     = healthMutationKind{action: "health.period_end_unmark", target: "period_end"}
	changeWebhookSaveMutation   = healthMutationKind{action: "settings.change_webhook_update", target: "change_webhook"}
	changeWebhookRemoveMutation = healthMutationKind{action: "settings.change_webhook_remove", target: "change_webhook"}
)

type currentAPIKeyAccountResponse struct {
	DisplayName         string `json:"display_name"`
	Timezone            string `json:"timezone"`
	Language            string `json:"language"`
	OnboardingCompleted bool   `json:"onboarding_completed"`
}

type currentAPIKeyKeyResponse struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	CreatedAt string `json:"created_at"`
}

type currentAPIKeyResponse struct {
	Account         currentAPIKeyAccountResponse `json:"account"`
	Key             *currentAPIKeyKeyResponse    `json:"key"`
	Scopes          []string                     `json:"scopes"`
	RequestTimezone string                       `json:"request_timezone"`
}

// GetCurrentAPIKey describes the account a request acts for and, for a key
// request, the key itself: its name and scope, and the scopes that scope
// includes, so a client knows up front what it may do. It never returns the key.
func (handler *Handler) GetCurrentAPIKey(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	response := currentAPIKeyResponse{
		Account: currentAPIKeyAccountResponse{
			DisplayName:         strings.TrimSpace(user.DisplayName),
			Timezone:            strings.TrimSpace(user.Timezone),
			Language:            strings.TrimSpace(user.InterfaceLanguage),
			OnboardingCompleted: user.OnboardingCompleted,
		},
		Scopes:          []string{},
		RequestTimezone: handler.requestLocation(c).String(),
	}
	if info, byKey := currentAPIKeyInfo(c); byKey {
		response.Key = &currentAPIKeyKeyResponse{
			ID:        info.ID,
			Name:      info.Name,
			Scope:     info.Scope,
			CreatedAt: info.CreatedAt.UTC().Format(time.RFC3339),
		}
		for _, scope := range services.APIKeyScopes {
			if services.APIKeyScopeAllows(info.Scope, scope) {
				response.Scopes = append(response.Scopes, scope)
			}
		}
	} else {
		// A signed-in owner can do everything a key can.
		response.Scopes = append(response.Scopes, services.APIKeyScopes...)
	}
	return c.JSON(response)
}

type changeFeedResponse struct {
	Days    []dayResponse `json:"days"`
	Deleted []string      `json:"deleted"`
	Reset   bool          `json:"reset"`
	Cursor  string        `json:"cursor"`
}

func invalidChangeCursorErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "invalid change cursor")
}

func changeFeedLoadErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusInternalServerError, APIErrorCategoryInternal, "failed to load changes")
}

// GetChanges answers what changed for the owner after the since cursor: changed
// days, deleted dates, whether everything was wiped, and the next cursor. With no
// cursor it answers every day with reset true, which is a full sync.
func (handler *Handler) GetChanges(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	since, err := services.ParseChangeFeedCursor(c.Query("since"))
	if err != nil {
		return handler.respondMappedError(c, invalidChangeCursorErrorSpec())
	}
	feed, err := handler.changeFeedService.ChangesSince(c.Context(), user, since, handler.clockNow())
	if err != nil {
		return handler.respondMappedError(c, changeFeedLoadErrorSpec())
	}
	deleted := make([]string, 0, len(feed.Deleted))
	for _, date := range feed.Deleted {
		deleted = append(deleted, services.CalendarDayKey(date))
	}
	return c.JSON(changeFeedResponse{
		Days:    newDayResponses(feed.Days),
		Deleted: deleted,
		Reset:   feed.Reset,
		Cursor:  feed.Cursor.UTC().Format(time.RFC3339Nano),
	})
}

// UnmarkCycleStart removes the manual cycle-start mark from a day. The day's
// period flag and flow stay as they are.
func (handler *Handler) UnmarkCycleStart(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failMutation(c, cycleStartUnmarkMutation, unauthorizedErrorSpec())
	}
	location := handler.requestLocation(c)
	day, err := services.ParseDayDate(c.Params("date"), location)
	if err != nil {
		return handler.failMutation(c, cycleStartUnmarkMutation, invalidDateErrorSpec())
	}
	if err := handler.dayService.UnmarkCycleStart(c.Context(), user.ID, day, handler.clockNow().In(location), location); err != nil {
		return handler.failMutation(c, cycleStartUnmarkMutation, mapDayUpsertError(err))
	}
	handler.logMutationSuccess(c, cycleStartUnmarkMutation)
	if isHTMX(c) {
		c.Set("HX-Trigger", "calendar-day-updated")
		c.Set("HX-Refresh", "true")
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.JSON(fiber.Map{"ok": true})
}

// MarkPeriodEnd records the day as the last day of its period: the unlogged
// days since the period started become period days, and the running period
// ends here instead of at the configured length.
func (handler *Handler) MarkPeriodEnd(c fiber.Ctx) error {
	return handler.writePeriodEnd(c, periodEndMarkMutation, handler.dayService.MarkPeriodEnd)
}

// UnmarkPeriodEnd takes the period-end mark off a day. The days it filled stay.
func (handler *Handler) UnmarkPeriodEnd(c fiber.Ctx) error {
	return handler.writePeriodEnd(c, periodEndUnmarkMutation, handler.dayService.UnmarkPeriodEnd)
}

func (handler *Handler) writePeriodEnd(c fiber.Ctx, mutation healthMutationKind, write func(context.Context, uint, time.Time, time.Time, *time.Location) error) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failMutation(c, mutation, unauthorizedErrorSpec())
	}
	location := handler.requestLocation(c)
	day, err := services.ParseDayDate(c.Params("date"), location)
	if err != nil {
		return handler.failMutation(c, mutation, invalidDateErrorSpec())
	}
	if err := write(c.Context(), user.ID, day, handler.clockNow().In(location), location); err != nil {
		return handler.failMutation(c, mutation, mapDayUpsertError(err))
	}
	handler.logMutationSuccess(c, mutation)
	if isHTMX(c) {
		c.Set("HX-Trigger", "calendar-day-updated")
		c.Set("HX-Refresh", "true")
		return c.SendStatus(fiber.StatusNoContent)
	}
	if acceptsJSON(c) || hasJSONBody(c) || c.Get(fiber.HeaderAuthorization) != "" {
		return c.JSON(fiber.Map{"ok": true})
	}
	if dayFormSource(c) == "calendar" {
		return redirectOrJSON(c, calendarDayPath(day))
	}
	return redirectOrJSON(c, "/dashboard")
}

type changeWebhookInput struct {
	URL string `json:"url" form:"change_webhook_url"`
}

func changeWebhookSaveErrorSpec(err error) APIErrorSpec {
	if errors.Is(err, services.ErrWebhookURLInvalid) {
		return globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "invalid change webhook url")
	}
	return globalErrorSpec(fiber.StatusInternalServerError, APIErrorCategoryInternal, "failed to update change webhook")
}

// UpdateChangeWebhook stores the URL told whenever the owner's days change. The
// URL is write-only, like the reminder webhook's: it is never rendered back.
func (handler *Handler) UpdateChangeWebhook(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failMutation(c, changeWebhookSaveMutation, unauthorizedErrorSpec())
	}
	var input changeWebhookInput
	if err := bindRequestBody(c, &input); err != nil || strings.TrimSpace(input.URL) == "" {
		return handler.failMutation(c, changeWebhookSaveMutation, changeWebhookSaveErrorSpec(services.ErrWebhookURLInvalid))
	}
	if err := handler.changeWebhookService.SaveURL(c.Context(), user.ID, input.URL); err != nil {
		return handler.failMutation(c, changeWebhookSaveMutation, changeWebhookSaveErrorSpec(err))
	}
	handler.logMutationSuccess(c, changeWebhookSaveMutation)
	const status = "change_webhook_saved"
	if acceptsJSON(c) {
		return c.JSON(fiber.Map{"ok": true, "status": status})
	}
	handler.setFlashCookie(c, FlashPayload{SettingsSuccess: status})
	return redirectOrJSON(c, "/settings")
}

// RemoveChangeWebhook turns change notices off.
func (handler *Handler) RemoveChangeWebhook(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.failMutation(c, changeWebhookRemoveMutation, unauthorizedErrorSpec())
	}
	if err := handler.changeWebhookService.SaveURL(c.Context(), user.ID, ""); err != nil {
		return handler.failMutation(c, changeWebhookRemoveMutation, changeWebhookSaveErrorSpec(err))
	}
	handler.logMutationSuccess(c, changeWebhookRemoveMutation)
	const status = "change_webhook_removed"
	if acceptsJSON(c) {
		return c.JSON(fiber.Map{"ok": true, "status": status})
	}
	handler.setFlashCookie(c, FlashPayload{SettingsSuccess: status})
	return redirectOrJSON(c, "/settings")
}

// NotifyDayChanges runs the rest of the chain and, when it was a successful
// write, schedules a change notice for the owner. Reads never notify.
func (handler *Handler) NotifyDayChanges(c fiber.Ctx) error {
	err := c.Next()
	switch c.Method() {
	case fiber.MethodGet, fiber.MethodHead, fiber.MethodOptions:
		return err
	}
	if err != nil || c.Response().StatusCode() >= fiber.StatusBadRequest {
		return err
	}
	handler.recordDaySource(c)
	// Only an owner who set a change webhook gets a notice scheduled: the user
	// row AuthRequired loaded carries the (encrypted) URL, so most writes cost
	// nothing here.
	if user, ok := currentUser(c); ok && handler.changeWebhookService != nil && strings.TrimSpace(user.ChangeWebhookURL) != "" {
		handler.changeWebhookService.Notify(user.ID)
	}
	return err
}

// recordDaySource stamps who changed a single day after a successful day
// write: a key request is labelled by its X-Source header, or else by the
// key's name; a web-app write clears the label. A deleted day has no row left
// to stamp.
func (handler *Handler) recordDaySource(c fiber.Ctx) {
	path := httpx.RoutingNormalizedPath(c.Path())
	if handler.changeFeedService == nil || c.Method() == fiber.MethodDelete && !strings.HasSuffix(path, "/cycle-start") && !strings.HasSuffix(path, "/period-end") {
		return
	}
	// The group middleware runs before the route's own parameters are bound,
	// so the date is read off the path: /api/v1/days/{date}[/cycle-start|/period-end].
	rest, isDay := strings.CutPrefix(path, "/api/v1/days/")
	if !isDay {
		return
	}
	rawDate, _, _ := strings.Cut(rest, "/")
	if rawDate == "" {
		return
	}
	user, ok := currentUser(c)
	if !ok {
		return
	}
	location := handler.requestLocation(c)
	day, err := services.ParseDayDate(rawDate, location)
	if err != nil {
		return
	}
	label := ""
	if info, isKey := currentAPIKeyInfo(c); isKey {
		label = services.NormalizeChangeSource(c.Get("X-Source"))
		if label == "" {
			label = info.Name
		}
	}
	if err := handler.changeFeedService.RecordDaySource(c.Context(), user.ID, day, location, label); err != nil {
		log.Printf("record day source: %v", err)
	}
}
