package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	FlowNone     = "none"
	FlowSpotting = "spotting"
	FlowLight    = "light"
	FlowMedium   = "medium"
	FlowHeavy    = "heavy"

	SexActivityNone        = "none"
	SexActivityProtected   = "protected"
	SexActivityUnprotected = "unprotected"

	CervicalMucusNone     = "none"
	CervicalMucusDry      = "dry"
	CervicalMucusMoist    = "moist"
	CervicalMucusCreamy   = "creamy"
	CervicalMucusEggWhite = "eggwhite"

	PregnancyTestNone     = "none"
	PregnancyTestNegative = "negative"
	PregnancyTestPositive = "positive"

	// OvulationTest* are the results of an LH (ovulation) test. Peak is the
	// highest reading a digital test shows; a plain strip records positive.
	OvulationTestNone     = "none"
	OvulationTestNegative = "negative"
	OvulationTestPositive = "positive"
	OvulationTestPeak     = "peak"
)

type DailyLog struct {
	ID            uint      `gorm:"primaryKey"`
	UserID        uint      `gorm:"not null;uniqueIndex:uidx_user_date"`
	Date          time.Time `gorm:"type:date;not null;uniqueIndex:uidx_user_date"`
	IsPeriod      bool      `gorm:"not null;default:false"`
	CycleStart    bool      `gorm:"column:cycle_start;not null;default:false"`
	IsUncertain   bool      `gorm:"column:is_uncertain;not null;default:false"`
	Flow          string    `gorm:"not null;default:none"`
	Mood          int       `gorm:"not null;default:0"`
	SexActivity   string    `gorm:"column:sex_activity;not null;default:none"`
	BBT           *float64  `gorm:"column:bbt"`
	CervicalMucus string    `gorm:"column:cervical_mucus;not null;default:none"`
	PregnancyTest string    `gorm:"column:pregnancy_test;not null;default:none"`
	OvulationTest string    `gorm:"column:ovulation_test;not null;default:none"`
	// Ovulation marks the day the owner records as the day they ovulated.
	Ovulation bool `gorm:"column:ovulation;not null;default:false"`
	// PeriodEnd marks the last bleeding day of a period. Like CycleStart it is
	// a mark rather than a field a day write states: POST/DELETE
	// /days/{d}/period-end set and clear it, and a write that stops the day
	// being a period day clears it.
	PeriodEnd       bool     `gorm:"column:period_end;not null;default:false"`
	CycleFactorKeys []string `gorm:"column:cycle_factor_keys;serializer:json"`
	SymptomIDs      []uint   `gorm:"serializer:json"`
	Notes           string
	// ChangedBy names who last changed the day through the API: the X-Source
	// label the client sent, or the key's name. Empty for a web-app change.
	ChangedBy string `gorm:"column:changed_by;not null;default:''"`
	CreatedAt time.Time
	UpdatedAt time.Time

	// HasSpottingSymptom is read-time context, never persisted: the owner's
	// built-in "Spotting" symptom is among SymptomIDs. A symptom is a per-owner
	// catalog row, so only the repository that loads the day can resolve it; the
	// cycle-boundary rule reads the flag to tell a spotting-only day from a
	// bleeding day without a catalog lookup of its own.
	HasSpottingSymptom bool `gorm:"-"`
}

func (logEntry *DailyLog) BeforeSave(*gorm.DB) error {
	if logEntry.CycleFactorKeys == nil {
		logEntry.CycleFactorKeys = []string{}
	}
	if !logEntry.Date.IsZero() {
		year, month, day := logEntry.Date.Date()
		logEntry.Date = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	return nil
}
