-- HearthCycle API expansion, part one. See the SQLite twin for the prose.
--
-- NOTE: keep prose in this file free of semicolons -- the migration runner
-- splits statements on the semicolon character without stripping SQL comments.

CREATE TABLE IF NOT EXISTS api_keys (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    key_hash TEXT NOT NULL,
    scope TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revealed_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_api_keys_key_hash ON api_keys (key_hash);

CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys (user_id);

INSERT INTO api_keys (user_id, name, key_hash, scope, created_at, revealed_at)
SELECT id, 'API key', api_key_hash, api_key_scope,
       COALESCE(api_key_created_at, NOW()),
       COALESCE(api_key_revealed_at, NOW())
FROM users
WHERE api_key_hash IS NOT NULL AND api_key_hash <> '' AND api_key_scope IS NOT NULL AND api_key_scope <> '';

UPDATE users SET api_key_hash = NULL, api_key_scope = NULL, api_key_created_at = NULL
WHERE api_key_hash IS NOT NULL;

CREATE TABLE IF NOT EXISTS day_tombstones (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    deleted_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, date)
);

CREATE INDEX IF NOT EXISTS idx_day_tombstones_user_deleted ON day_tombstones (user_id, deleted_at);

ALTER TABLE users ADD COLUMN IF NOT EXISTS data_reset_at TIMESTAMPTZ;

ALTER TABLE users ADD COLUMN IF NOT EXISTS change_webhook_url TEXT;
