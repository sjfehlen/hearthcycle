package services

import (
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
)

// CycleHistoryEntry is one cycle as the owner recorded it: a start, and for a
// finished cycle the day before the next start. Every figure is read off logged
// data; nothing here is projected.
type CycleHistoryEntry struct {
	Start time.Time
	// End is the last day of the cycle, the day before the next start. Zero for
	// the cycle still running.
	End time.Time
	// CycleLength is the finished cycle's length in days, 0 for the running one.
	CycleLength int
	// DaysSoFar is the running cycle's day count including today, 0 for a
	// finished one.
	DaysSoFar int
	// PeriodLength is the bleeding run that opened the cycle, in days.
	PeriodLength int
	Completed    bool
	// Uncertain marks a cycle whose start the owner logged as uncertain.
	Uncertain bool
	// FromStoredStart marks a cycle whose start is the owner's stored start
	// (users.last_period_start) rather than a logged period day.
	FromStoredStart bool
}

// BuildCycleHistory lists the owner's cycles, oldest first: every finished
// cycle CycleBoundaries finds in logs, then the running cycle if one has begun.
// It is the history the stats page's cycle stack draws, without the stack's
// display cap.
func BuildCycleHistory(user *models.User, logs []models.DailyLog, today time.Time, location *time.Location) []CycleHistoryEntry {
	ctx := BoundaryContextFor(user, today)
	starts := CycleBoundaries(logs, ctx)
	if len(starts) == 0 {
		return []CycleHistoryEntry{}
	}

	uncertainStart := map[string]bool{}
	for _, entry := range logs {
		if entry.CycleStart && entry.IsUncertain {
			uncertainStart[CalendarDayKey(CalendarDay(entry.Date, location))] = true
		}
	}

	storedStart := OnboardingBoundaryDay(ctx)
	fromStoredStart := func(start time.Time) bool {
		return !storedStart.IsZero() && CalendarDayKey(start) == CalendarDayKey(storedStart)
	}

	history := make([]CycleHistoryEntry, 0, len(starts))
	for _, span := range buildCompletedCycleSpans(logs, location, ctx) {
		history = append(history, CycleHistoryEntry{
			Start:           span.Start,
			End:             AddCalendarDays(span.NextStart, -1, location),
			CycleLength:     span.CycleLength,
			PeriodLength:    span.PeriodLength,
			Completed:       true,
			Uncertain:       uncertainStart[CalendarDayKey(span.Start)],
			FromStoredStart: fromStoredStart(span.Start),
		})
	}

	current := CalendarDay(starts[len(starts)-1], location)
	if !current.After(today) {
		periodLength := 0
		if cycles := buildCycles(starts, sortDailyLogs(logs)); len(cycles) > 0 {
			periodLength = cycles[len(cycles)-1].PeriodLength
		}
		history = append(history, CycleHistoryEntry{
			Start:           current,
			DaysSoFar:       CalendarDaysBetween(current, today) + 1,
			PeriodLength:    periodLength,
			Uncertain:       uncertainStart[CalendarDayKey(current)],
			FromStoredStart: fromStoredStart(current),
		})
	}
	return history
}

// PredictionDay is one day of the owner's projected calendar.
type PredictionDay struct {
	Date                 time.Time
	PeriodPredicted      bool
	PeriodStartWindow    bool
	PreFertile           bool
	Fertile              bool
	FertilePeak          bool
	Ovulation            bool
	TentativeOvulation   bool
	PeriodLogged         bool
	PeriodFertileOverlap bool
}

// HasAnyFlag reports whether the day carries any projection worth reporting.
func (day PredictionDay) HasAnyFlag() bool {
	return day.PeriodPredicted || day.PeriodStartWindow || day.PreFertile || day.Fertile ||
		day.FertilePeak || day.Ovulation || day.TentativeOvulation || day.PeriodLogged
}

// MaxPredictionRangeDays bounds one predictions request.
const MaxPredictionRangeDays = 366

// BuildPredictionDays answers the calendar's own day states for every day in
// from..to (inclusive), month by month, so an API client gets exactly the
// projection the calendar draws, withholding included. logs must cover
// CalendarLogRange of every month in the range.
func BuildPredictionDays(user *models.User, from time.Time, to time.Time, logs []models.DailyLog, stats CycleStats, now time.Time, location *time.Location) []PredictionDay {
	days := []PredictionDay{}
	fromKey, toKey := CalendarDayKey(from), CalendarDayKey(to)
	month := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC)
	for !month.After(last) {
		for _, state := range BuildCalendarDayStates(user, month, logs, stats, now, location) {
			if !state.InMonth || state.DateString < fromKey || state.DateString > toKey {
				continue
			}
			days = append(days, PredictionDay{
				Date:                 state.Date,
				PeriodPredicted:      state.IsPredicted,
				PeriodStartWindow:    state.IsPredictedStartWindow,
				PreFertile:           state.IsPreFertile,
				Fertile:              state.IsFertility,
				FertilePeak:          state.IsFertilityPeak,
				Ovulation:            state.IsOvulation,
				TentativeOvulation:   state.IsTentativeOvulation,
				PeriodLogged:         state.IsPeriod,
				PeriodFertileOverlap: state.IsPredictedFertileOverlap,
			})
		}
		month = month.AddDate(0, 1, 0)
	}
	return days
}
