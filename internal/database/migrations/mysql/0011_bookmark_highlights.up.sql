CREATE TABLE IF NOT EXISTS bookmark_highlight(
    id INT(11) NOT NULL AUTO_INCREMENT,
    bookmark_id INT(11) NOT NULL,
    text MEDIUMTEXT NOT NULL,
    anchor_text MEDIUMTEXT NOT NULL,
    prefix MEDIUMTEXT NOT NULL,
    suffix MEDIUMTEXT NOT NULL,
    paragraph_text MEDIUMTEXT NOT NULL,
    paragraph_hash VARCHAR(64) NOT NULL,
    start_offset INT(11) NOT NULL DEFAULT 0,
    end_offset INT(11) NOT NULL DEFAULT 0,
    location_label VARCHAR(500) NOT NULL DEFAULT '',
    anchor_hash CHAR(64) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(id),
    UNIQUE KEY bookmark_highlight_anchor_UNIQUE (bookmark_id, anchor_hash),
    KEY bookmark_highlight_bookmark_id_idx (bookmark_id, status),
    CONSTRAINT bookmark_highlight_bookmark_FK FOREIGN KEY(bookmark_id)
        REFERENCES bookmark(id) ON DELETE CASCADE
) CHARACTER SET utf8mb4;
