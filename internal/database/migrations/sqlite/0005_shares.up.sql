-- Bookmark resource ownership used by share authorization. Existing bookmarks
-- are assigned to the earliest administrator account when one exists.
ALTER TABLE bookmark ADD COLUMN owner_id INTEGER;

UPDATE bookmark
SET owner_id = (
    SELECT id FROM account WHERE owner = 1 ORDER BY id ASC LIMIT 1
)
WHERE owner_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_bookmark_owner_id ON bookmark(owner_id);

CREATE TABLE IF NOT EXISTS bookmark_share (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    token         TEXT NOT NULL UNIQUE,
    bookmark_id   INTEGER NOT NULL,
    owner_id      INTEGER,
    password_hash TEXT NOT NULL DEFAULT '',
    expires_at    TEXT,
    revoked_at    TEXT,
    created_at    TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT bookmark_share_bookmark_id_fk FOREIGN KEY (bookmark_id)
        REFERENCES bookmark(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bookmark_share_token
    ON bookmark_share(token);

CREATE INDEX IF NOT EXISTS idx_bookmark_share_bookmark_id
    ON bookmark_share(bookmark_id);

CREATE INDEX IF NOT EXISTS idx_bookmark_share_owner_id
    ON bookmark_share(owner_id);

CREATE INDEX IF NOT EXISTS idx_bookmark_share_active
    ON bookmark_share(bookmark_id, revoked_at, expires_at);
