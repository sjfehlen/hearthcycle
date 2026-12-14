package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/db"
	"github.com/sjfehlen/hearthcycle/internal/models"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

// HearthCycle API additions, driven through the production stack with a key:
// the key-information route, the change feed, removing a cycle start, and the
// timezone a key request is answered in.

func TestAPIKeyCurrentDescribesTheKeyAndItsScopes(t *testing.T) {
	app, database, userID := newAPIKeyTestApp(t)
	if err := database.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
		"display_name": "Sam",
		"timezone":     "America/Chicago",
	}).Error; err != nil {
		t.Fatalf("seed profile: %v", err)
	}
	key := mintAPIKey(t, database, userID, services.APIKeyScopePeriod)

	status, body, headers := keyRequest(t, app, key, http.MethodGet, "/api/v1/api-key/current", "")
	if status != http.StatusOK {
		t.Fatalf("GET /api-key/current = %d: %s", status, body)
	}
	var got struct {
		Account struct {
			DisplayName         string `json:"display_name"`
			Timezone            string `json:"timezone"`
			OnboardingCompleted bool   `json:"onboarding_completed"`
		} `json:"account"`
		Key *struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"key"`
		Scopes          []string `json:"scopes"`
		RequestTimezone string   `json:"request_timezone"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode: %v: %s", err, body)
	}
	if got.Account.DisplayName != "Sam" || got.Account.Timezone != "America/Chicago" || !got.Account.OnboardingCompleted {
		t.Fatalf("account = %+v, want Sam in America/Chicago, onboarded", got.Account)
	}
	if got.Key == nil || got.Key.Scope != "period" || got.Key.Name != "test period" {
		t.Fatalf("key = %+v, want the period key by name", got.Key)
	}
	if strings.Join(got.Scopes, ",") != "read,period" {
		t.Fatalf("scopes = %v, want read,period", got.Scopes)
	}
	if strings.Contains(body, "ovk_") {
		t.Fatalf("the answer carried the key: %s", body)
	}
	// Item 2: with no timezone on the request, the owner's stored one applies.
	if got.RequestTimezone != "America/Chicago" || headers.Get("X-HearthCycle-Timezone") != "America/Chicago" {
		t.Fatalf("request timezone = %q (header %q), want the owner's stored America/Chicago", got.RequestTimezone, headers.Get("X-HearthCycle-Timezone"))
	}

	// The request can name its own timezone, by query or header.
	_, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/api-key/current?tz="+url.QueryEscape("Europe/Berlin"), "")
	if !strings.Contains(body, `"request_timezone":"Europe/Berlin"`) {
		t.Fatalf("?tz=Europe/Berlin was not applied: %s", body)
	}
	// An invalid zone falls back rather than failing the request.
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/api-key/current?tz=Not/AZone", "")
	if status != http.StatusOK || !strings.Contains(body, `"request_timezone":"America/Chicago"`) {
		t.Fatalf("an invalid tz = %d %s, want the stored zone", status, body)
	}
}

func TestAPIKeyCanRemoveACycleStartAndKeepsTheFlow(t *testing.T) {
	app, database, userID := newAPIKeyTestApp(t)
	key := mintAPIKey(t, database, userID, services.APIKeyScopePeriod)
	day := time.Now().UTC().Format("2006-01-02")

	if status, body, _ := keyRequest(t, app, key, http.MethodPatch, "/api/v1/days/"+day, `{"is_period":true,"flow":"heavy"}`); status >= 400 {
		t.Fatalf("log period = %d: %s", status, body)
	}
	if status, body, _ := keyRequest(t, app, key, http.MethodPost, "/api/v1/days/"+day+"/cycle-start", ""); status >= 400 {
		t.Fatalf("mark cycle start = %d: %s", status, body)
	}
	status, body, _ := keyRequest(t, app, key, http.MethodDelete, "/api/v1/days/"+day+"/cycle-start", "")
	if status != http.StatusOK {
		t.Fatalf("DELETE cycle-start = %d: %s", status, body)
	}
	_, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/days/"+day, "")
	if !strings.Contains(body, `"cycle_start":false`) || !strings.Contains(body, `"flow":"heavy"`) || !strings.Contains(body, `"is_period":true`) {
		t.Fatalf("after removing the start the day = %s, want no start but the period and its flow kept", body)
	}
	if status, _, _ := keyRequest(t, app, key, http.MethodDelete, "/api/v1/days/"+day+"/cycle-start", ""); status != http.StatusNotFound {
		t.Fatalf("removing a start that is not there = %d, want 404", status)
	}

	readKey := mintAPIKey(t, database, userID, services.APIKeyScopeRead)
	if status, _, _ := keyRequest(t, app, readKey, http.MethodDelete, "/api/v1/days/"+day+"/cycle-start", ""); status != http.StatusForbidden {
		t.Fatalf("a read key removing a start = %d, want 403", status)
	}
}

type changeFeedForTest struct {
	Days []struct {
		Date     string `json:"date"`
		IsPeriod bool   `json:"is_period"`
	} `json:"days"`
	Deleted []string `json:"deleted"`
	Reset   bool     `json:"reset"`
	Cursor  string   `json:"cursor"`
}

func readChangeFeed(t *testing.T, status int, body string) changeFeedForTest {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("GET /changes = %d: %s", status, body)
	}
	var feed changeFeedForTest
	if err := json.Unmarshal([]byte(body), &feed); err != nil {
		t.Fatalf("decode changes: %v: %s", err, body)
	}
	return feed
}

func TestChangeFeedReportsEditsDeletionsAndWipes(t *testing.T) {
	app, database, userID := newAPIKeyTestApp(t)
	key := mintAPIKey(t, database, userID, services.APIKeyScopePeriod)
	day := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	fullStatus, fullBody, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/changes", "")
	full := readChangeFeed(t, fullStatus, fullBody)
	if !full.Reset || full.Cursor == "" {
		t.Fatalf("a feed without a cursor = %+v, want a full sync (reset) with a cursor", full)
	}
	if status, _, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/changes?since=yesterday", ""); status != http.StatusBadRequest {
		t.Fatalf("an invalid cursor = %d, want 400", status)
	}

	since := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	if status, body, _ := keyRequest(t, app, key, http.MethodPatch, "/api/v1/days/"+day, `{"is_period":true}`); status >= 400 {
		t.Fatalf("log period = %d: %s", status, body)
	}
	status, body, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/changes?since="+url.QueryEscape(since), "")
	feed := readChangeFeed(t, status, body)
	if feed.Reset {
		t.Fatalf("an incremental feed reported a reset: %s", body)
	}
	found := false
	for _, changed := range feed.Days {
		if changed.Date == day && changed.IsPeriod {
			found = true
		}
	}
	if !found {
		t.Fatalf("the feed since %s did not report the logged day %s: %s", since, day, body)
	}

	// Delete the day through the repository delete the browser's DELETE
	// reaches (a key may not delete days), which must leave a tombstone.
	since = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	dayStart, _ := time.Parse("2006-01-02", day)
	if err := db.NewRepositories(database).DailyLogs.DeleteByUserAndDayRange(context.Background(), userID, dayStart, dayStart.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("delete day: %v", err)
	}
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/changes?since="+url.QueryEscape(since), "")
	feed = readChangeFeed(t, status, body)
	if len(feed.Deleted) != 1 || feed.Deleted[0] != day {
		t.Fatalf("deleted = %v, want [%s]: %s", feed.Deleted, day, body)
	}

	// A wipe after the cursor makes the feed start over.
	if err := database.Model(&models.User{}).Where("id = ?", userID).Update("data_reset_at", time.Now().UTC()).Error; err != nil {
		t.Fatalf("mark reset: %v", err)
	}
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/changes?since="+url.QueryEscape(since), "")
	if feed = readChangeFeed(t, status, body); !feed.Reset {
		t.Fatalf("a feed across a wipe = %s, want reset", body)
	}
}

func TestAPIKeyReadsCyclesPredictionsSettingsSymptomsAndPregnancy(t *testing.T) {
	app, database, userID := newAPIKeyTestApp(t)
	key := mintAPIKey(t, database, userID, services.APIKeyScopePeriod)
	today := time.Now().UTC()
	for _, daysAgo := range []int{58, 57, 30, 29, 2, 1} {
		day := today.AddDate(0, 0, -daysAgo).Format("2006-01-02")
		if status, body, _ := keyRequest(t, app, key, http.MethodPatch, "/api/v1/days/"+day, `{"is_period":true}`); status >= 400 {
			t.Fatalf("seed %s = %d: %s", day, status, body)
		}
	}

	status, body, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/cycles", "")
	if status != http.StatusOK {
		t.Fatalf("GET /cycles = %d: %s", status, body)
	}
	var cycles struct {
		Cycles []struct {
			Start       string `json:"start"`
			CycleLength *int   `json:"cycle_length"`
			Completed   bool   `json:"completed"`
		} `json:"cycles"`
	}
	if err := json.Unmarshal([]byte(body), &cycles); err != nil {
		t.Fatalf("decode cycles: %v", err)
	}
	if len(cycles.Cycles) < 2 {
		t.Fatalf("cycles = %s, want the finished cycles and the running one", body)
	}
	last := cycles.Cycles[len(cycles.Cycles)-1]
	if last.Completed || last.CycleLength != nil || last.Start != today.AddDate(0, 0, -2).Format("2006-01-02") {
		t.Fatalf("the running cycle = %+v, want it open from two days ago", last)
	}
	if first := cycles.Cycles[len(cycles.Cycles)-2]; !first.Completed || first.CycleLength == nil || *first.CycleLength != 28 {
		t.Fatalf("the last finished cycle = %+v, want 28 days", first)
	}

	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/predictions", "")
	if status != http.StatusOK || !strings.Contains(body, `"periods":[{`) || !strings.Contains(body, `"disclaimer":"`) {
		t.Fatalf("GET /predictions = %d %s, want a predicted period and the disclaimer", status, body)
	}
	if status, _, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/predictions?from=2026-01-01&to=2027-06-01", ""); status != http.StatusBadRequest {
		t.Fatalf("an over-long prediction range = %d, want 400", status)
	}

	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/users/current/settings", "")
	if status != http.StatusOK || !strings.Contains(body, `"cycle_length":`) || strings.Contains(body, "http") {
		t.Fatalf("GET /users/current/settings = %d %s, want the settings and no URL", status, body)
	}

	if status, body, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/symptoms", ""); status != http.StatusOK {
		t.Fatalf("GET /symptoms with a key = %d: %s", status, body)
	}

	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy", "")
	if status != http.StatusOK || !strings.Contains(body, `"active":false`) {
		t.Fatalf("GET /pregnancy when not pregnant = %d %s", status, body)
	}
	if status, _, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy/timeline", ""); status != http.StatusConflict {
		t.Fatalf("GET /pregnancy/timeline when not pregnant = %d, want 409", status)
	}
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy/weeks/20", "")
	if status != http.StatusOK || !strings.Contains(body, `"size_comparison":"banana"`) {
		t.Fatalf("GET /pregnancy/weeks/20 = %d %s", status, body)
	}
	if status, _, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy/weeks/3", ""); status != http.StatusBadRequest {
		t.Fatalf("week 3 = %d, want 400", status)
	}

	due := today.AddDate(0, 0, 140).Format("2006-01-02")
	if err := database.Model(&models.User{}).Where("id = ?", userID).Update("pregnancy_due_date", due).Error; err != nil {
		t.Fatalf("declare pregnancy: %v", err)
	}
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy", "")
	if status != http.StatusOK || !strings.Contains(body, `"weeks":20`) || !strings.Contains(body, `"this_week":{`) {
		t.Fatalf("GET /pregnancy at 20 weeks = %d %s", status, body)
	}
	status, body, _ = keyRequest(t, app, key, http.MethodGet, "/api/v1/pregnancy/timeline", "")
	if status != http.StatusOK || !strings.Contains(body, `"state":"current"`) {
		t.Fatalf("GET /pregnancy/timeline = %d %s", status, body)
	}
}

func TestAPIKeyLogAndManageScopesAndChangeSource(t *testing.T) {
	app, database, userID := newAPIKeyTestApp(t)
	period := mintAPIKey(t, database, userID, services.APIKeyScopePeriod)
	logKey := mintAPIKey(t, database, userID, services.APIKeyScopeLog)
	manage := mintAPIKey(t, database, userID, services.APIKeyScopeManage)
	day := time.Now().UTC().AddDate(0, 0, -3).Format("2006-01-02")

	if status, _, _ := keyRequest(t, app, period, http.MethodPatch, "/api/v1/days/"+day, `{"mood":4}`); status != http.StatusForbidden {
		t.Fatalf("a period key writing mood = %d, want 403", status)
	}
	if status, body, _ := keyRequest(t, app, logKey, http.MethodPatch, "/api/v1/days/"+day, `{"mood":4,"notes":"from HA"}`); status != http.StatusOK {
		t.Fatalf("a log key writing mood = %d: %s", status, body)
	}
	_, body, _ := keyRequest(t, app, logKey, http.MethodGet, "/api/v1/days/"+day, "")
	if !strings.Contains(body, `"changed_by":"test log"`) || !strings.Contains(body, `"mood":4`) {
		t.Fatalf("the day = %s, want mood 4 changed by the key's name", body)
	}

	// X-Source names the change instead of the key.
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/days/"+day, strings.NewReader(`{"mood":5}`))
	request.Header.Set("Authorization", "Bearer "+logKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Source", "Home Assistant (Sam)")
	response, err := app.Test(request)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("PATCH with X-Source = %v %v", response, err)
	}
	_, body, _ = keyRequest(t, app, logKey, http.MethodGet, "/api/v1/days/"+day, "")
	if !strings.Contains(body, `"changed_by":"Home Assistant (Sam)"`) {
		t.Fatalf("the day = %s, want the X-Source label", body)
	}

	if status, _, _ := keyRequest(t, app, period, http.MethodDelete, "/api/v1/days/"+day, ""); status != http.StatusForbidden {
		t.Fatalf("a period key deleting a day = %d, want 403", status)
	}
	if status, body, _ := keyRequest(t, app, logKey, http.MethodDelete, "/api/v1/days/"+day, ""); status >= 400 {
		t.Fatalf("a log key deleting a day = %d: %s", status, body)
	}

	due := time.Now().UTC().AddDate(0, 0, 200).Format("2006-01-02")
	if status, body, _ := keyRequest(t, app, logKey, http.MethodPut, "/api/v1/users/current/pregnancy", `{"due_date":"`+due+`"}`); status != http.StatusOK {
		t.Fatalf("a log key starting pregnancy = %d: %s", status, body)
	}
	if status, body, _ := keyRequest(t, app, logKey, http.MethodDelete, "/api/v1/users/current/pregnancy", ""); status != http.StatusOK {
		t.Fatalf("a log key ending pregnancy = %d: %s", status, body)
	}

	if status, _, _ := keyRequest(t, app, logKey, http.MethodPatch, "/api/v1/users/current/reminders", `{"reminder_lead_days":2}`); status != http.StatusForbidden {
		t.Fatalf("a log key changing reminders = %d, want 403", status)
	}
	if status, body, _ := keyRequest(t, app, manage, http.MethodPatch, "/api/v1/users/current/reminders", `{"reminder_lead_days":2}`); status != http.StatusOK {
		t.Fatalf("a manage key changing reminders = %d: %s", status, body)
	}
	if status, body, _ := keyRequest(t, app, manage, http.MethodPost, "/api/v1/users/current/change-webhook", `{"url":"https://hooks.example.test/hc"}`); status != http.StatusOK {
		t.Fatalf("a manage key setting the change webhook = %d: %s", status, body)
	}
}

// TestStoredStartUnderANonPeriodRowIsVisibleAndWithdrawable pins the fix for a
// stored last period start that a later mood-only row on its date hid: /cycles
// still counted it, but no read showed it and no write could clear it.
func TestStoredStartUnderANonPeriodRowIsVisibleAndWithdrawable(t *testing.T) {
	for _, withdraw := range []struct {
		name   string
		method string
		suffix string
		body   string
	}{
		{"cycle-start delete", http.MethodDelete, "/cycle-start", ""},
		{"patch is_period false", http.MethodPatch, "", `{"is_period":false}`},
	} {
		t.Run(withdraw.name, func(t *testing.T) {
			app, database, userID := newAPIKeyTestApp(t)
			key := mintAPIKey(t, database, userID, services.APIKeyScopeLog)
			today := time.Now().UTC()
			dayOf := func(daysAgo int) string { return today.AddDate(0, 0, -daysAgo).Format("2006-01-02") }
			for _, daysAgo := range []int{58, 57, 30, 29} {
				if status, body, _ := keyRequest(t, app, key, http.MethodPatch, "/api/v1/days/"+dayOf(daysAgo), `{"is_period":true}`); status >= 400 {
					t.Fatalf("seed %s = %d: %s", dayOf(daysAgo), status, body)
				}
			}
			stored := dayOf(44)
			storedDay, _ := time.Parse("2006-01-02", stored)
			if err := database.Model(&models.User{}).Where("id = ?", userID).Update("last_period_start", storedDay).Error; err != nil {
				t.Fatalf("store the start: %v", err)
			}
			if status, body, _ := keyRequest(t, app, key, http.MethodPatch, "/api/v1/days/"+stored, `{"mood":5}`); status >= 400 {
				t.Fatalf("mood on the stored start = %d: %s", status, body)
			}

			cycleStarts := func() map[string]bool {
				t.Helper()
				status, body, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/cycles", "")
				if status != http.StatusOK {
					t.Fatalf("GET /cycles = %d: %s", status, body)
				}
				var decoded struct {
					Cycles []struct {
						Start           string `json:"start"`
						FromStoredStart bool   `json:"from_stored_start"`
					} `json:"cycles"`
				}
				if err := json.Unmarshal([]byte(body), &decoded); err != nil {
					t.Fatalf("decode cycles: %v", err)
				}
				starts := map[string]bool{}
				for _, cycle := range decoded.Cycles {
					starts[cycle.Start] = cycle.FromStoredStart
				}
				return starts
			}
			if flagged, ok := cycleStarts()[stored]; !ok || !flagged {
				t.Fatalf("/cycles must list the stored start %s with from_stored_start: %v", stored, cycleStarts())
			}

			if status, body, _ := keyRequest(t, app, key, withdraw.method, "/api/v1/days/"+stored+withdraw.suffix, withdraw.body); status >= 400 {
				t.Fatalf("withdraw = %d: %s", status, body)
			}
			if _, ok := cycleStarts()[stored]; ok {
				t.Fatalf("the stored start %s must be gone after the withdrawal: %v", stored, cycleStarts())
			}
			var user models.User
			if err := database.First(&user, userID).Error; err != nil {
				t.Fatalf("load user: %v", err)
			}
			if user.LastPeriodStart != nil {
				t.Fatalf("last_period_start = %v, want cleared", user.LastPeriodStart)
			}
			_, body, _ := keyRequest(t, app, key, http.MethodGet, "/api/v1/days/"+stored, "")
			if !strings.Contains(body, `"mood":5`) {
				t.Fatalf("the withdrawal must keep the day's mood: %s", body)
			}
		})
	}
}
