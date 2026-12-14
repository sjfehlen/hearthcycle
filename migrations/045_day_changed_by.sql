-- HearthCycle: who last changed a day (the API key name or the X-Source label
-- a client sent). Empty for changes made in the web app.
ALTER TABLE daily_logs ADD COLUMN changed_by TEXT NOT NULL DEFAULT '';
