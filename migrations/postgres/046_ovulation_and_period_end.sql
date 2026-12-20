-- HearthCycle: ovulation tracking and an explicit period end. See the SQLite
-- migration of the same number for the column semantics.
--
-- NOTE: keep prose in this file free of semicolons -- the migration runner
-- splits statements on the semicolon character without stripping SQL comments.
ALTER TABLE daily_logs ADD COLUMN IF NOT EXISTS ovulation_test TEXT NOT NULL DEFAULT 'none';
ALTER TABLE daily_logs ADD COLUMN IF NOT EXISTS ovulation BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE daily_logs ADD COLUMN IF NOT EXISTS period_end BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS track_ovulation BOOLEAN NOT NULL DEFAULT FALSE;
