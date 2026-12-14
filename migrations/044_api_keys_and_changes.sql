-- HearthCycle API expansion, part one.
--
--   api_keys            -- several named keys per owner, replacing the single
--                          key kept on users (migration 042). Each row holds the
--                          keyed MAC of one key, never the key. The existing key
--                          is moved over under the name "API key", so a client
--                          that already holds it keeps working.
--   day_tombstones      -- one row per deleted day, so GET /api/v1/changes can
--                          report deletions as well as edits.
--   data_reset_at       -- when the owner last wiped all data. A change feed
--                          older than this has to start over.
--   change_webhook_url  -- CIPHERTEXT of the URL told about day changes, aad-bound
--                          to the owner like webhook_url. The notice carries no
--                          health data.
--
-- NOTE: keep prose in this file free of semicolons -- the migration runner
-- splits statements on the semicolon character without stripping SQL comments.

CREATE TABLE IF NOT EXISTS api_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    key_hash TEXT NOT NULL,
    scope TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revealed_at DATETIME,
    last_used_at DATETIME,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_api_keys_key_hash ON api_keys (key_hash);

CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys (user_id);

INSERT INTO api_keys (user_id, name, key_hash, scope, created_at, revealed_at)
SELECT id, 'API key', api_key_hash, api_key_scope,
       COALESCE(api_key_created_at, CURRENT_TIMESTAMP),
       COALESCE(api_key_revealed_at, CURRENT_TIMESTAMP)
FROM users
WHERE api_key_hash IS NOT NULL AND api_key_hash <> '' AND api_key_scope IS NOT NULL AND api_key_scope <> '';

UPDATE users SET api_key_hash = NULL, api_key_scope = NULL, api_key_created_at = NULL
WHERE api_key_hash IS NOT NULL;

CREATE TABLE IF NOT EXISTS day_tombstones (
    user_id INTEGER NOT NULL,
    date DATE NOT NULL,
    deleted_at DATETIME NOT NULL,
    PRIMARY KEY (user_id, date),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_day_tombstones_user_deleted ON day_tombstones (user_id, deleted_at);

ALTER TABLE users ADD COLUMN data_reset_at DATETIME;

ALTER TABLE users ADD COLUMN change_webhook_url TEXT;
