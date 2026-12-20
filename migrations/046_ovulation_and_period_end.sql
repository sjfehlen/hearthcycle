-- HearthCycle: ovulation tracking and an explicit period end.
-- ovulation_test is the day's LH (ovulation) test result: none, negative,
-- positive or peak. ovulation marks a day the owner records as the day they
-- ovulated. period_end marks the last bleeding day of a period, so the
-- running period ends there instead of at the configured length.
-- track_ovulation shows the ovulation fields in the day editor.
ALTER TABLE daily_logs ADD COLUMN ovulation_test TEXT NOT NULL DEFAULT 'none';
ALTER TABLE daily_logs ADD COLUMN ovulation BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE daily_logs ADD COLUMN period_end BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN track_ovulation BOOLEAN NOT NULL DEFAULT 0;
