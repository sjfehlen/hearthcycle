package services

import (
	"testing"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
)

func peDay(t *testing.T, iso string) time.Time {
	t.Helper()
	parsed, err := time.Parse("2006-01-02", iso)
	if err != nil {
		t.Fatalf("parse %q: %v", iso, err)
	}
	return parsed
}

func TestBuildCyclesStopsThePeriodAtAMarkedEnd(t *testing.T) {
	start := peDay(t, "2026-11-01")
	logs := []models.DailyLog{
		{Date: start, IsPeriod: true, CycleStart: true},
		{Date: peDay(t, "2026-11-02"), IsPeriod: true},
		{Date: peDay(t, "2026-11-03"), IsPeriod: true, PeriodEnd: true},
		{Date: peDay(t, "2026-11-04"), IsPeriod: true},
	}
	cycles := buildCycles([]time.Time{start}, logs)
	if len(cycles) != 1 {
		t.Fatalf("cycles = %d, want 1", len(cycles))
	}
	if cycles[0].PeriodLength != 3 {
		t.Fatalf("period length = %d, want 3", cycles[0].PeriodLength)
	}
	if !cycles[0].PeriodEnd.Equal(peDay(t, "2026-11-03")) {
		t.Fatalf("period end = %v, want 2026-11-03", cycles[0].PeriodEnd)
	}
}

func TestRunningPeriodHasEndedAtAMarkedEnd(t *testing.T) {
	cycles := []detectedCycle{{Start: peDay(t, "2026-12-15"), PeriodEnd: peDay(t, "2026-12-17")}}
	rule := runningPeriodRule{today: peDay(t, "2026-12-18"), periodLength: 6}
	if !runningPeriodHasEnded(cycles, rule) {
		t.Fatal("a marked end must end the running period before the configured length")
	}
	cycles[0].PeriodEnd = time.Time{}
	if runningPeriodHasEnded(cycles, rule) {
		t.Fatal("without a mark the configured length still applies")
	}
}

func TestInferLHOvulationDatePrefersThePeakAndStepsOneDay(t *testing.T) {
	start := peDay(t, "2026-11-01")
	next := peDay(t, "2026-11-29")
	logs := []models.DailyLog{
		{Date: peDay(t, "2026-11-12"), OvulationTest: models.OvulationTestNegative},
		{Date: peDay(t, "2026-11-13"), OvulationTest: models.OvulationTestPositive},
		{Date: peDay(t, "2026-11-14"), OvulationTest: models.OvulationTestPeak},
	}
	got := inferLHOvulationDate(logs, start, next, time.UTC)
	if !got.Equal(peDay(t, "2026-11-15")) {
		t.Fatalf("LH ovulation = %v, want the day after the first peak", got)
	}
	got = inferLHOvulationDate(logs[:2], start, next, time.UTC)
	if !got.Equal(peDay(t, "2026-11-14")) {
		t.Fatalf("LH ovulation = %v, want the day after the first positive", got)
	}
}

func TestInferObservedOvulationDatePrefersTheOwnersMark(t *testing.T) {
	start := peDay(t, "2026-11-01")
	next := peDay(t, "2026-11-29")
	logs := []models.DailyLog{
		{Date: peDay(t, "2026-11-13"), OvulationTest: models.OvulationTestPeak},
		{Date: peDay(t, "2026-11-16"), Ovulation: true},
	}
	got := inferObservedOvulationDate(logs, start, next, time.UTC)
	if !got.Equal(peDay(t, "2026-11-16")) {
		t.Fatalf("observed ovulation = %v, want the marked day", got)
	}
}

func TestOvulationTestNormalization(t *testing.T) {
	for in, want := range map[string]string{"": "none", "PEAK": "peak", " positive ": "positive", "weird": "none"} {
		if got := NormalizeDayOvulationTest(in); got != want {
			t.Errorf("NormalizeDayOvulationTest(%q) = %q, want %q", in, got, want)
		}
	}
	if IsValidDayOvulationTest("weird") {
		t.Error("an unknown result must be refused")
	}
}
