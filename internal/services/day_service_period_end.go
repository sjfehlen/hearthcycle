package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
)

// ErrPeriodEndDateInvalid refuses a period-end mark on a day in the future, or
// on a day no period that has started can reach: there is no cycle start on or
// before it within maxPeriodEndSpanDays.
var ErrPeriodEndDateInvalid = errors.New("period end date invalid")

// ErrNoPeriodEndOnDay answers an unmark of a day that carries no period-end mark.
var ErrNoPeriodEndOnDay = errors.New("no period end on day")

// ErrPeriodEndFailed wraps a storage failure of a period-end write.
var ErrPeriodEndFailed = errors.New("period end write failed")

// maxPeriodEndSpanDays is the furthest a period end may sit from the start of
// its period, counted inclusively. It matches the reach buildCycles reads a
// period's length over (the start plus ten days).
const maxPeriodEndSpanDays = 11

// periodEndLookbackDays is how far before the marked day the cycle start is
// searched for: wide enough that the clustering rules see the whole period and
// the bleeding before it.
const periodEndLookbackDays = 60

// MarkPeriodEnd records day as the last bleeding day of the period it belongs
// to. Every day from that period's start through day becomes a period day: a
// day without a row gets a bare period row carrying the flow of the period day
// before it, and a saved non-period day is ticked. day carries the period-end
// mark afterwards, and any other period-end mark in the same period is cleared,
// so a period has at most one end.
//
// The running period then ends on day instead of at the configured period
// length (runningPeriodHasEnded), and the period's length is counted up to and
// including day (buildCycles).
func (service *DayService) MarkPeriodEnd(ctx context.Context, userID uint, day time.Time, now time.Time, location *time.Location) error {
	if location == nil {
		location = time.UTC
	}
	dayStart, _ := DayRange(day, location)
	today := DateAtLocation(now, location)
	if CalendarDaysBetween(CalendarDay(dayStart, location), today) < 0 {
		return ErrPeriodEndDateInvalid
	}

	if err := service.withinTransaction(ctx, func(txLogs DayLogRepository) error {
		txService, err := service.lockedTxService(ctx, txLogs, userID)
		if err != nil {
			return wrapPeriodEndFailure(err)
		}
		storedStart, err := txService.storedStart(ctx, userID)
		if err != nil {
			return wrapPeriodEndFailure(err)
		}

		from := AddCalendarDays(CalendarDay(dayStart, location), -periodEndLookbackDays, location)
		windowEnd := AddCalendarDays(CalendarDay(dayStart, location), maxPeriodEndSpanDays, location)
		logs, err := txService.FetchLogsForUser(ctx, userID, from, windowEnd, location)
		if err != nil {
			return wrapPeriodEndFailure(err)
		}

		boundaryCtx := BoundaryContextFor(&models.User{LastPeriodStart: storedStart}, today)
		periodStart := time.Time{}
		for _, start := range CycleBoundaries(filterLogsNotAfter(logs, dateOnly(dayStart)), boundaryCtx) {
			if !dateOnly(start).After(dateOnly(dayStart)) {
				periodStart = dateOnly(start)
			}
		}
		if periodStart.IsZero() {
			return ErrPeriodEndDateInvalid
		}
		span := CalendarDaysBetween(periodStart, dateOnly(dayStart)) + 1
		if span < 1 || span > maxPeriodEndSpanDays {
			return ErrPeriodEndDateInvalid
		}

		byDay := make(map[time.Time]models.DailyLog, len(logs))
		for _, entry := range logs {
			byDay[dateOnly(entry.Date)] = entry
		}

		flow := models.FlowNone
		for offset := 0; offset < span; offset++ {
			target := periodStart.AddDate(0, 0, offset)
			entry, found := byDay[target]
			isEnd := offset == span-1
			switch {
			case !found:
				created := newAutoFilledPeriodEntry(userID, target, flow)
				created.PeriodEnd = isEnd
				if err := txLogs.Create(ctx, &created); err != nil {
					return wrapPeriodEndFailure(err)
				}
			default:
				changed := false
				if !entry.IsPeriod {
					entry.IsPeriod = true
					entry.Flow = flow
					changed = true
				}
				if NormalizeDayFlow(entry.Flow) != models.FlowNone {
					flow = NormalizeDayFlow(entry.Flow)
				}
				if entry.PeriodEnd != isEnd {
					entry.PeriodEnd = isEnd
					changed = true
				}
				if changed {
					if err := txLogs.Save(ctx, &entry); err != nil {
						return wrapPeriodEndFailure(err)
					}
				}
			}
		}

		// Clear a period end left on a later day of the same period.
		for target, entry := range byDay {
			if !entry.PeriodEnd || !target.After(dateOnly(dayStart)) {
				continue
			}
			if CalendarDaysBetween(periodStart, target) >= maxPeriodEndSpanDays {
				continue
			}
			entry.PeriodEnd = false
			if err := txLogs.Save(ctx, &entry); err != nil {
				return wrapPeriodEndFailure(err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	service.refreshDerivedCycleSettings(ctx, userID, now, location)
	return nil
}

// UnmarkPeriodEnd takes the period-end mark off a day. The period days the mark
// filled stay as they are; only the end goes, so the running period is again
// as long as the configured period length says.
func (service *DayService) UnmarkPeriodEnd(ctx context.Context, userID uint, day time.Time, now time.Time, location *time.Location) error {
	if location == nil {
		location = time.UTC
	}
	dayStart, dayEnd := DayRange(day, location)
	if err := service.withinTransaction(ctx, func(txLogs DayLogRepository) error {
		entry, found, err := txLogs.FindByUserAndDayRangeForUpdate(ctx, userID, dayStart, dayEnd)
		if err != nil {
			return wrapPeriodEndFailure(err)
		}
		if !found || !entry.PeriodEnd {
			return ErrNoPeriodEndOnDay
		}
		entry.PeriodEnd = false
		if err := txLogs.Save(ctx, &entry); err != nil {
			return wrapPeriodEndFailure(err)
		}
		return nil
	}); err != nil {
		return err
	}
	service.refreshDerivedCycleSettings(ctx, userID, now, location)
	return nil
}

func wrapPeriodEndFailure(err error) error {
	if errors.Is(err, ErrPeriodEndDateInvalid) || errors.Is(err, ErrNoPeriodEndOnDay) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrPeriodEndFailed, err)
}
