CREATE TABLE IF NOT EXISTS bookmark_highlight(
    id INTEGER NOT NULL,
    bookmark_id INTEGER NOT NULL,
    text TEXT NOT NULL,
    anchor_text TEXT NOT NULL,
    prefix TEXT NOT NULL DEFAULT '',
    suffix TEXT NOT NULL DEFAULT '',
    paragraph_text TEXT NOT NULL,
    paragraph_hash TEXT NOT NULL,
    start_offset INTEGER NOT NULL DEFAULT 0,
    end_offset INTEGER NOT NULL DEFAULT 0,
    location_label TEXT NOT NULL DEFAULT '',
    anchor_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT bookmark_highlight_PK PRIMARY KEY(id),
    CONSTRAINT bookmark_highlight_bookmark_FK FOREIGN KEY(bookmark_id)
        REFERENCES bookmark(id) ON DELETE CASCADE,
    CONSTRAINT bookmark_highlight_anchor_UNIQUE UNIQUE(bookmark_id, anchor_hash)
);

CREATE INDEX IF NOT EXISTS bookmark_highlight_bookmark_id_idx
    ON bookmark_highlight(bookmark_id, status);
