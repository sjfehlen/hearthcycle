package api

import (
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sjfehlen/hearthcycle/internal/httpx"
	"github.com/sjfehlen/hearthcycle/internal/models"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

// API key authentication.
//
// A request that carries an Authorization: Bearer header is authenticated by
// that key and by nothing else: the auth cookie it may also carry is never
// consulted, and a key that does not resolve is a 401 that does not fall back to
// the cookie. The two credential kinds therefore never mix inside one request.
//
// A key is accepted on exactly the routes in apiKeyRoutes and nowhere else. That
// table is the whole policy: a route that is not listed refuses every key with a
// 403 whatever its scope, so a route added later is closed to keys until someone
// opens it here on purpose. TestAPIKeyIsRefusedOnEveryRouteOutsideItsTable walks
// the registered routes to hold that.
//
// The same table decides the CSRF skip (IsAPIKeyRequest). A key request carries
// no ambient credential — a browser never attaches an Authorization header to a
// cross-site request on its own — so there is nothing for a forged request to
// ride, and the cookie-bound CSRF token has no meaning for it. The skip is
// limited to the listed routes so it can never stand in for CSRF on a route that
// is not key-reachable.

const (
	contextAPIKeyScopeKey = "current_api_key_scope"
	contextAPIKeyInfoKey  = "current_api_key_info"

	// apiKeyTimezoneQuery and apiKeyTimezoneHeader let a key request name the
	// timezone its dates are read in. Without either, the owner's stored
	// timezone applies (see resolveAPIKeyRequestTimezone).
	apiKeyTimezoneQuery  = "tz"
	apiKeyTimezoneHeader = "X-Timezone"
	// apiKeyTimezoneResponseHeader reports the timezone a key request was
	// answered in, so a client can tell which "today" it got.
	apiKeyTimezoneResponseHeader = "X-HearthCycle-Timezone" // #nosec G101 -- response header name, not a credential.

	apiKeyBearerScheme = "bearer"
	apiKeyScopeErrKey  = "api key scope" // #nosec G101 -- error spec key, not a credential.
)

type apiKeyRoute struct {
	method   string
	segments []string
	// minScope is the weakest scope that may use the route. Scopes are
	// ordered (services.APIKeyScopeAllows): read < period < log < manage.
	minScope string
	// allowBeforeOnboarding lets the route answer for an owner who has not
	// finished onboarding.
	allowBeforeOnboarding bool
}

// apiKeyRoutes is the allowlist. ":date" stands for one path segment.
var apiKeyRoutes = []apiKeyRoute{
	{method: fiber.MethodGet, segments: []string{"api", "v1", "api-key", "current"}, minScope: services.APIKeyScopeRead, allowBeforeOnboarding: true},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "stats", "overview"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "changes"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "cycles"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "predictions"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "symptoms"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "users", "current", "settings"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "pregnancy"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "pregnancy", "timeline"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "pregnancy", "weeks", ":week"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "days"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodGet, segments: []string{"api", "v1", "days", ":date"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodHead, segments: []string{"api", "v1", "days", ":date"}, minScope: services.APIKeyScopeRead},
	{method: fiber.MethodPost, segments: []string{"api", "v1", "days", ":date", "cycle-start"}, minScope: services.APIKeyScopePeriod},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "days", ":date", "cycle-start"}, minScope: services.APIKeyScopePeriod},
	{method: fiber.MethodPost, segments: []string{"api", "v1", "days", ":date", "period-end"}, minScope: services.APIKeyScopePeriod},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "days", ":date", "period-end"}, minScope: services.APIKeyScopePeriod},
	{method: fiber.MethodPatch, segments: []string{"api", "v1", "days", ":date"}, minScope: services.APIKeyScopePeriod},
	{method: fiber.MethodPut, segments: []string{"api", "v1", "days", ":date"}, minScope: services.APIKeyScopeLog},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "days", ":date"}, minScope: services.APIKeyScopeLog},
	{method: fiber.MethodPut, segments: []string{"api", "v1", "users", "current", "pregnancy"}, minScope: services.APIKeyScopeLog},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "users", "current", "pregnancy"}, minScope: services.APIKeyScopeLog},
	{method: fiber.MethodPost, segments: []string{"api", "v1", "users", "current", "webhook"}, minScope: services.APIKeyScopeManage},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "users", "current", "webhook"}, minScope: services.APIKeyScopeManage},
	{method: fiber.MethodPatch, segments: []string{"api", "v1", "users", "current", "reminders"}, minScope: services.APIKeyScopeManage},
	{method: fiber.MethodPost, segments: []string{"api", "v1", "users", "current", "change-webhook"}, minScope: services.APIKeyScopeManage},
	{method: fiber.MethodDelete, segments: []string{"api", "v1", "users", "current", "change-webhook"}, minScope: services.APIKeyScopeManage},
}

// apiKeyDayPatchFields are the only members an API-key PATCH of a day may name:
// the period flag and flow, each with its base_ twin. Everything else the day
// carries is out of reach of the period scope.
var apiKeyDayPatchFields = map[string]struct{}{
	"is_period":      {},
	"flow":           {},
	"base_is_period": {},
	"base_flow":      {},
}

// bearerAPIKey returns the credential of an Authorization: Bearer header and
// whether the request presented one at all. A header with another scheme is not
// a key request.
func bearerAPIKey(c fiber.Ctx) (string, bool) {
	header := strings.TrimSpace(c.Get(fiber.HeaderAuthorization))
	scheme, credential, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, apiKeyBearerScheme) {
		return "", false
	}
	return strings.TrimSpace(credential), true
}

// matchAPIKeyRoute finds the table entry for a request, or reports none. It
// decides on the routing-normalised paths it is handed and refuses any spelling the router
// might rewrite before matching (dot or empty segments), the same posture the
// onboarding gate takes: an unusual path is never granted what a plain one is.
func matchAPIKeyRoute(method string, wirePath string, routed string) (apiKeyRoute, bool) {
	// Both paths arrive already routing-normalised (see apiKeyRouteForRequest).
	if wirePath != routed || path.Clean(routed) != routed {
		return apiKeyRoute{}, false
	}
	segments := strings.Split(strings.TrimPrefix(routed, "/"), "/")
	for _, route := range apiKeyRoutes {
		if route.method != method || len(route.segments) != len(segments) {
			continue
		}
		matched := true
		for index, want := range route.segments {
			if segments[index] == "" || (!strings.HasPrefix(want, ":") && want != segments[index]) {
				matched = false
				break
			}
		}
		if matched {
			return route, true
		}
	}
	return apiKeyRoute{}, false
}

func apiKeyRouteForRequest(c fiber.Ctx) (apiKeyRoute, bool) {
	wire := httpx.RoutingNormalizedPath(string(c.Request().URI().PathOriginal()))
	routed := httpx.RoutingNormalizedPath(c.Path())
	return matchAPIKeyRoute(c.Method(), wire, routed)
}

// IsAPIKeyRequest reports whether the request is a bearer-key request for a
// route a key may reach. It is the predicate the CSRF middleware skips on.
func IsAPIKeyRequest(c fiber.Ctx) bool {
	if _, presented := bearerAPIKey(c); !presented {
		return false
	}
	_, listed := apiKeyRouteForRequest(c)
	return listed
}

func apiKeyScopeAllows(scope string, required string) bool {
	return services.APIKeyScopeAllows(scope, required)
}

func apiKeyScopeErrorSpec() APIErrorSpec {
	return globalErrorSpec(fiber.StatusForbidden, APIErrorCategoryForbidden, apiKeyScopeErrKey)
}

// currentAPIKeyScope returns the scope of the key that authenticated this
// request, or false for a request authenticated by session cookie.
func currentAPIKeyScope(c fiber.Ctx) (string, bool) {
	scope, ok := c.Locals(contextAPIKeyScopeKey).(string)
	return scope, ok
}

// currentAPIKeyInfo returns the key that authenticated this request, or false
// for a request authenticated by session cookie.
func currentAPIKeyInfo(c fiber.Ctx) (services.APIKeyInfo, bool) {
	info, ok := c.Locals(contextAPIKeyInfoKey).(services.APIKeyInfo)
	return info, ok
}

// authRequiredByAPIKey is AuthRequired for a request that presented a bearer
// credential.
func (handler *Handler) authRequiredByAPIKey(c fiber.Ctx, presented string) error {
	user, keyInfo, ok, err := handler.apiKeyService.ResolveKey(c.Context(), presented, handler.clockNow())
	if err != nil {
		// A fault is not a refusal: the key may be good.
		handler.logSecurityEvent(c, "auth.api_key", "failure", securityEventField("reason", "key resolve failed"))
		return handler.respondSessionFault(c)
	}
	if !ok {
		handler.logSecurityEvent(c, "auth.api_key", "denied", securityEventField("reason", "invalid key"))
		c.Set(fiber.HeaderWWWAuthenticate, "Bearer")
		return handler.respondGlobalMappedError(c, unauthorizedErrorSpec())
	}

	scope := keyInfo.Scope
	route, listed := apiKeyRouteForRequest(c)
	if !listed || !apiKeyScopeAllows(scope, route.minScope) {
		spec := apiKeyScopeErrorSpec()
		handler.logSecurityError(c, "access.api_key_scope", spec)
		return handler.respondGlobalMappedError(c, spec)
	}

	c.Locals(contextUserKey, &user)
	c.Locals(contextAPIKeyScopeKey, scope)
	c.Locals(contextAPIKeyInfoKey, keyInfo)
	// The key-information route answers before onboarding is done, so a client
	// can tell the owner why nothing else works yet.
	if !route.allowBeforeOnboarding && services.RequiresOnboarding(&user) {
		return handler.respondGlobalMappedError(c, onboardingRequiredErrorSpec())
	}
	handler.resolveAPIKeyRequestTimezone(c, &user)
	return c.Next()
}

// RestrictAPIKeyDayPatch holds a key-authenticated day PATCH to the period
// fields. A request authenticated by session is untouched: this guards only what
// a period-scoped key may write, and the full-day editor keeps its reach.
func (handler *Handler) RestrictAPIKeyDayPatch(c fiber.Ctx) error {
	scope, byKey := currentAPIKeyScope(c)
	if !byKey {
		return c.Next()
	}
	// A form body or a query string is read by other paths in the day writer
	// than the JSON members checked below, so a key is held to JSON.
	if !hasJSONBody(c) {
		return handler.respondGlobalMappedError(c, invalidPayloadErrorSpec())
	}
	members := map[string]json.RawMessage{}
	if err := json.Unmarshal(c.Body(), &members); err != nil {
		return handler.respondGlobalMappedError(c, invalidPayloadErrorSpec())
	}
	// The log scope and above may name every day field; only the period
	// scope is held to the period members.
	if apiKeyScopeAllows(scope, services.APIKeyScopeLog) {
		return c.Next()
	}
	for name := range members {
		if _, allowed := apiKeyDayPatchFields[name]; !allowed {
			spec := apiKeyScopeErrorSpec()
			handler.logSecurityError(c, "access.api_key_scope", spec)
			return handler.respondGlobalMappedError(c, spec)
		}
	}
	return c.Next()
}

// resolveAPIKeyRequestTimezone picks the timezone a key request's dates are read
// in: the tz query parameter, else the X-Timezone header, else the legacy
// timezone header, else the owner's stored timezone, else the server's. A key
// request never sets the timezone cookie, and an invalid value falls through to
// the next source rather than failing the request.
func (handler *Handler) resolveAPIKeyRequestTimezone(c fiber.Ctx, user *models.User) {
	fallback := handler.location
	if user != nil {
		if location, _, ok := parseRequestTimezone(user.Timezone); ok {
			fallback = location
		}
	}
	location := fallback
	for _, candidate := range []string{c.Query(apiKeyTimezoneQuery), c.Get(apiKeyTimezoneHeader), c.Get(timezoneHeaderName)} {
		if parsed, _, ok := parseRequestTimezone(candidate); ok {
			location = parsed
			break
		}
	}
	if location == nil {
		location = time.UTC
	}
	c.Locals(contextLocationKey, location)
	c.Set(apiKeyTimezoneResponseHeader, location.String())
}
