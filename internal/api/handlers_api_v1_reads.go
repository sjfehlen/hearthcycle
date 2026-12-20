package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

// HearthCycle read API: cycle history, the projected calendar, the owner's
// settings, and the pregnancy views, each answered with the same figures the
// web pages show.

const defaultPredictionRangeDays = 90

type cycleHistoryResponse struct {
	Start        string  `json:"start"`
	End          *string `json:"end"`
	CycleLength  *int    `json:"cycle_length"`
	DaysSoFar    *int    `json:"days_so_far,omitempty"`
	PeriodLength int     `json:"period_length"`
	Completed    bool    `json:"completed"`
	Uncertain    bool    `json:"uncertain"`
	// FromStoredStart: the start is the stored last period start, not a logged day.
	FromStoredStart bool `json:"from_stored_start"`
}

// GetCycles answers the owner's cycle history, oldest first, optionally
// narrowed to cycles that start inside from..to.
func (handler *Handler) GetCycles(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	location := handler.requestLocation(c)
	now := handler.clockNow().In(location)
	today := services.DateAtLocation(now, location)

	var from, to time.Time
	if c.Query("from") != "" || c.Query("to") != "" {
		parsedFrom, parsedTo, err := services.ParseDayRange(c.Query("from"), c.Query("to"), location)
		if err != nil {
			return handler.respondMappedError(c, mapDayRangeError(err))
		}
		from, to = parsedFrom, parsedTo
	}

	historyFrom, historyTo := services.StatsOverviewRange(today)
	logs, err := handler.dayService.FetchLogsForUser(c.Context(), user.ID, historyFrom, historyTo, location)
	if err != nil {
		return handler.respondMappedError(c, dayLogsFetchErrorSpec())
	}

	cycles := []cycleHistoryResponse{}
	for _, entry := range services.BuildCycleHistory(user, logs, today, location) {
		if !from.IsZero() && (entry.Start.Before(services.CalendarDay(from, location)) || entry.Start.After(services.CalendarDay(to, location))) {
			continue
		}
		row := cycleHistoryResponse{
			Start:           entry.Start.Format("2006-01-02"),
			PeriodLength:    entry.PeriodLength,
			Completed:       entry.Completed,
			Uncertain:       entry.Uncertain,
			FromStoredStart: entry.FromStoredStart,
		}
		if entry.Completed {
			end := entry.End.Format("2006-01-02")
			length := entry.CycleLength
			row.End, row.CycleLength = &end, &length
		} else {
			days := entry.DaysSoFar
			row.DaysSoFar = &days
		}
		cycles = append(cycles, row)
	}
	return c.JSON(fiber.Map{"cycles": cycles})
}

type predictionDayResponse struct {
	Date               string `json:"date"`
	PeriodLogged       bool   `json:"period_logged"`
	PeriodPredicted    bool   `json:"period_predicted"`
	PeriodStartWindow  bool   `json:"period_start_window"`
	PreFertile         bool   `json:"pre_fertile"`
	Fertile            bool   `json:"fertile"`
	FertilePeak        bool   `json:"fertile_peak"`
	Ovulation          bool   `json:"ovulation"`
	TentativeOvulation bool   `json:"tentative_ovulation"`
}

type predictionRangeResponse struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// GetPredictions answers the projected calendar for from..to: every day the
// calendar marks, plus the predicted periods and fertile windows as ranges.
// It defaults to today and the 90 days after it.
func (handler *Handler) GetPredictions(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	location := handler.requestLocation(c)
	now := handler.clockNow().In(location)
	today := services.DateAtLocation(now, location)

	rawFrom, rawTo := c.Query("from"), c.Query("to")
	if rawFrom == "" {
		rawFrom = today.Format("2006-01-02")
	}
	if rawTo == "" {
		parsedFrom, err := services.ParseDayDate(rawFrom, location)
		if err != nil {
			return handler.respondMappedError(c, mapDayRangeError(services.ErrDayRangeFromInvalid))
		}
		rawTo = services.AddCalendarDays(parsedFrom, defaultPredictionRangeDays, location).Format("2006-01-02")
	}
	from, to, err := services.ParseDayRange(rawFrom, rawTo, location)
	if err != nil {
		return handler.respondMappedError(c, mapDayRangeError(err))
	}
	if services.CalendarDaysBetween(from, to) >= services.MaxPredictionRangeDays {
		return handler.respondMappedError(c, globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "prediction range too long"))
	}

	statsFrom, statsTo := services.StatsOverviewRange(now)
	stats, _, err := handler.statsService.BuildCycleStatsForRange(c.Context(), user, statsFrom, statsTo, now, location)
	if err != nil {
		return handler.respondMappedError(c, statsFetchErrorSpec())
	}
	firstMonth := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	lastMonth := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC)
	logFrom, _ := services.CalendarLogRange(firstMonth)
	_, logTo := services.CalendarLogRange(lastMonth)
	logs, err := handler.dayService.FetchLogsForUser(c.Context(), user.ID, logFrom, logTo, location)
	if err != nil {
		return handler.respondMappedError(c, dayLogsFetchErrorSpec())
	}

	days := services.BuildPredictionDays(user, from, to, logs, stats, now, location)
	response := struct {
		From           string                    `json:"from"`
		To             string                    `json:"to"`
		Days           []predictionDayResponse   `json:"days"`
		Periods        []predictionRangeResponse `json:"periods"`
		FertileWindows []predictionRangeResponse `json:"fertile_windows"`
		OvulationDays  []string                  `json:"ovulation_days"`
		Disclaimer     string                    `json:"disclaimer"`
	}{
		From:           from.Format("2006-01-02"),
		To:             to.Format("2006-01-02"),
		Days:           []predictionDayResponse{},
		Periods:        predictionRanges(days, func(day services.PredictionDay) bool { return day.PeriodPredicted }),
		FertileWindows: predictionRanges(days, func(day services.PredictionDay) bool { return day.Fertile || day.FertilePeak }),
		OvulationDays:  []string{},
		Disclaimer:     handler.medicalDisclaimer(c),
	}
	for _, day := range days {
		if day.Ovulation {
			response.OvulationDays = append(response.OvulationDays, day.Date.Format("2006-01-02"))
		}
		if !day.HasAnyFlag() {
			continue
		}
		response.Days = append(response.Days, predictionDayResponse{
			Date:               day.Date.Format("2006-01-02"),
			PeriodLogged:       day.PeriodLogged,
			PeriodPredicted:    day.PeriodPredicted,
			PeriodStartWindow:  day.PeriodStartWindow,
			PreFertile:         day.PreFertile,
			Fertile:            day.Fertile,
			FertilePeak:        day.FertilePeak,
			Ovulation:          day.Ovulation,
			TentativeOvulation: day.TentativeOvulation,
		})
	}
	return c.JSON(response)
}

// predictionRanges folds consecutive days that match into start..end ranges.
func predictionRanges(days []services.PredictionDay, match func(services.PredictionDay) bool) []predictionRangeResponse {
	ranges := []predictionRangeResponse{}
	open := false
	for index, day := range days {
		if !match(day) {
			open = false
			continue
		}
		key := day.Date.Format("2006-01-02")
		if open && index > 0 && services.CalendarDaysBetween(days[index-1].Date, day.Date) == 1 {
			ranges[len(ranges)-1].End = key
			continue
		}
		ranges = append(ranges, predictionRangeResponse{Start: key, End: key})
		open = true
	}
	return ranges
}

// GetCurrentUserSettings answers the owner's cycle and tracking settings. It
// carries no secret: a webhook is reported as configured or not, never by URL.
func (handler *Handler) GetCurrentUserSettings(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	location := handler.requestLocation(c)
	today := services.DateAtLocation(handler.clockNow().In(location), location)

	visibility := services.TrackingVisibilityForUser(user)
	var lastPeriodStart *string
	if user.LastPeriodStart != nil && !user.LastPeriodStart.IsZero() {
		value := user.LastPeriodStart.Format("2006-01-02")
		lastPeriodStart = &value
	}
	return c.JSON(fiber.Map{
		"cycle": fiber.Map{
			"cycle_length":        user.CycleLength,
			"period_length":       user.PeriodLength,
			"luteal_phase":        user.LutealPhase,
			"auto_period_fill":    user.AutoPeriodFill,
			"irregular_cycle":     user.IrregularCycle,
			"unpredictable_cycle": user.UnpredictableCycle,
			"last_period_start":   lastPeriodStart,
		},
		"tracking": fiber.Map{
			"show_bbt":               visibility.ShowBBTField,
			"show_cervical_mucus":    visibility.ShowCervicalMucus,
			"show_ovulation":         visibility.ShowOvulation,
			"show_sex_chip":          visibility.ShowSexChip,
			"show_cycle_factors":     visibility.ShowCycleFactors,
			"show_notes_field":       visibility.ShowNotesField,
			"temperature_unit":       user.TemperatureUnit,
			"show_historical_phases": user.ShowHistoricalPhases,
		},
		"profile": fiber.Map{
			"display_name":       user.DisplayName,
			"timezone":           user.Timezone,
			"interface_language": user.InterfaceLanguage,
			"week_starts_on":     services.NormalizeWeekStart(user.WeekStartsOn),
			"age_group":          user.AgeGroup,
			"usage_goal":         user.UsageGoal,
		},
		"notifications": fiber.Map{
			"webhook_enabled":           user.WebhookEnabled,
			"webhook_configured":        strings.TrimSpace(user.WebhookURL) != "",
			"webhook_notify_period":     user.WebhookNotifyPeriod,
			"webhook_notify_ovulation":  user.WebhookNotifyOvulation,
			"reminder_lead_days":        user.ReminderLeadDays,
			"change_webhook_configured": strings.TrimSpace(user.ChangeWebhookURL) != "",
		},
		"pregnancy": newPregnancyDTO(services.ResolvePregnancyStatus(user, today)),
	})
}

type pregnancyWeekResponse struct {
	Week           int      `json:"week"`
	SizeComparison string   `json:"size_comparison"`
	SizeLabel      string   `json:"size_label"`
	LengthCM       float64  `json:"length_cm"`
	Development    string   `json:"development"`
	Milestones     []string `json:"milestones"`
}

func newPregnancyWeekResponse(messages map[string]string, info services.PregnancyWeekInfo, week int) pregnancyWeekResponse {
	milestones := []string{}
	for _, key := range services.PregnancyMilestoneKeys(week) {
		milestones = append(milestones, translateMessage(messages, key))
	}
	return pregnancyWeekResponse{
		Week:           week,
		SizeComparison: info.FruitID,
		SizeLabel:      translateMessage(messages, info.FruitKey),
		LengthCM:       info.LengthCM,
		Development:    translateMessage(messages, info.DevKey),
		Milestones:     milestones,
	}
}

// GetPregnancy answers the pregnancy status, this week's reference card, and
// the journal totals since the pregnancy's implied first day. An owner who is
// not pregnant gets {"active": false}.
func (handler *Handler) GetPregnancy(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	language, messages, now := handler.currentPageViewContext(c)
	location := handler.requestLocation(c)
	today := services.DateAtLocation(now, location)
	status := services.ResolvePregnancyStatus(user, today)
	if !status.Active {
		return c.JSON(fiber.Map{"status": newPregnancyDTO(status), "disclaimer": handler.medicalDisclaimer(c)})
	}

	logs, err := handler.dayService.FetchLogsForUser(c.Context(), user.ID, status.LastPeriodStart, today, location)
	if err != nil {
		return handler.respondMappedError(c, dayLogsFetchErrorSpec())
	}
	page := services.BuildPregnancyPageView(status, logs, language)
	response := fiber.Map{
		"status":            newPregnancyDTO(status),
		"last_period_start": status.LastPeriodStart.Format("2006-01-02"),
		"journal": fiber.Map{
			"days_logged":  page.Summary.DaysLogged,
			"mood_days":    page.Summary.MoodDays,
			"mood_average": page.Summary.MoodAverage,
		},
		"disclaimer": handler.medicalDisclaimer(c),
	}
	if info, ok := services.PregnancyWeekInfoFor(status.Weeks); ok {
		response["this_week"] = newPregnancyWeekResponse(messages, info, status.Weeks)
	}
	return c.JSON(response)
}

// GetPregnancyTimeline answers the pregnancy laid out week by week, with the
// journal figures for every week already begun. 404 when not pregnant.
func (handler *Handler) GetPregnancyTimeline(c fiber.Ctx) error {
	user, ok := currentUser(c)
	if !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	language, messages, now := handler.currentPageViewContext(c)
	location := handler.requestLocation(c)
	today := services.DateAtLocation(now, location)
	status := services.ResolvePregnancyStatus(user, today)
	if !status.Active {
		return handler.respondMappedError(c, pregnancyNotActiveErrorSpec())
	}
	logs, err := handler.dayService.FetchLogsForUser(c.Context(), user.ID, status.LastPeriodStart, today, location)
	if err != nil {
		return handler.respondMappedError(c, dayLogsFetchErrorSpec())
	}
	page := services.BuildPregnancyPageView(status, logs, language)

	type timelineWeek struct {
		pregnancyWeekResponse
		State       string  `json:"state"`
		DaysLogged  int     `json:"days_logged"`
		MoodDays    int     `json:"mood_days"`
		MoodAverage float64 `json:"mood_average"`
	}
	weeks := make([]timelineWeek, 0, len(page.Weeks))
	for _, week := range page.Weeks {
		info, _ := services.PregnancyWeekInfoFor(week.Week)
		weeks = append(weeks, timelineWeek{
			pregnancyWeekResponse: newPregnancyWeekResponse(messages, info, week.Week),
			State:                 week.State,
			DaysLogged:            week.DaysLogged,
			MoodDays:              week.MoodDays,
			MoodAverage:           week.MoodAverage,
		})
	}
	return c.JSON(fiber.Map{
		"status":     newPregnancyDTO(status),
		"weeks":      weeks,
		"disclaimer": handler.medicalDisclaimer(c),
	})
}

// GetPregnancyWeek answers the reference card for one gestational week, 4 to
// 42. It needs no active pregnancy: it is fixed reference text.
func (handler *Handler) GetPregnancyWeek(c fiber.Ctx) error {
	if _, ok := currentUser(c); !ok {
		return handler.respondMappedError(c, unauthorizedErrorSpec())
	}
	week, err := strconv.Atoi(c.Params("week"))
	if err != nil || week < 4 || week > 42 {
		return handler.respondMappedError(c, globalErrorSpec(fiber.StatusBadRequest, APIErrorCategoryValidation, "invalid pregnancy week"))
	}
	info, _ := services.PregnancyWeekInfoFor(week)
	_, messages, _ := handler.currentPageViewContext(c)
	return c.JSON(fiber.Map{
		"week":       newPregnancyWeekResponse(messages, info, week),
		"disclaimer": handler.medicalDisclaimer(c),
	})
}
