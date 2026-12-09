-- Bookmark resource ownership used by share authorization.
ALTER TABLE bookmark ADD COLUMN owner_id BIGINT REFERENCES account(id) ON DELETE SET NULL;

UPDATE bookmark
SET owner_id = (
    SELECT id FROM account WHERE owner = TRUE ORDER BY id ASC LIMIT 1
)
WHERE owner_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_bookmark_owner_id ON bookmark(owner_id);

CREATE TABLE IF NOT EXISTS bookmark_share (
    id            BIGSERIAL PRIMARY KEY,
    token         VARCHAR(64) NOT NULL UNIQUE,
    bookmark_id   INTEGER NOT NULL REFERENCES bookmark(id) ON DELETE CASCADE,
    owner_id       BIGINT NULL,
    password_hash VARCHAR(255) NOT NULL DEFAULT '',
    expires_at    TIMESTAMP(0) NULL,
    revoked_at    TIMESTAMP(0) NULL,
    created_at    TIMESTAMP(0) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP(0) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bookmark_share_token ON bookmark_share(token);
CREATE INDEX IF NOT EXISTS idx_bookmark_share_bookmark_id ON bookmark_share(bookmark_id);
CREATE INDEX IF NOT EXISTS idx_bookmark_share_owner_id ON bookmark_share(owner_id);
CREATE INDEX IF NOT EXISTS idx_bookmark_share_active ON bookmark_share(bookmark_id, revoked_at, expires_at);
