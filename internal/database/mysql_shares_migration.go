package database

import (
	"context"
	"database/sql"
	"fmt"
)

// migrateMySQLShares applies the share schema with separate statements so the
// migration remains compatible with MySQL/MariaDB connections that do not enable
// multi-statement execution.
func migrateMySQLShares(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE bookmark ADD COLUMN owner_id INT(11) NULL`,
		`UPDATE bookmark
		 SET owner_id = (
		     SELECT id FROM (
		         SELECT id FROM account WHERE owner = 1 ORDER BY id ASC LIMIT 1
		     ) AS earliest_owner
		 )
		 WHERE owner_id IS NULL`,
		`CREATE INDEX idx_bookmark_owner_id ON bookmark(owner_id)`,
		`CREATE TABLE IF NOT EXISTS bookmark_share (
			id            INT(11) NOT NULL AUTO_INCREMENT,
			token         VARCHAR(64) NOT NULL,
			bookmark_id   INT(11) NOT NULL,
			owner_id      INT(11) NULL,
			password_hash VARCHAR(255) NOT NULL DEFAULT '',
			expires_at    DATETIME NULL,
			revoked_at    DATETIME NULL,
			created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			PRIMARY KEY (id),
			UNIQUE KEY bookmark_share_token_UNIQUE (token),
			KEY idx_bookmark_share_bookmark_id (bookmark_id),
			KEY idx_bookmark_share_owner_id (owner_id),
			KEY idx_bookmark_share_active (bookmark_id, revoked_at, expires_at),
			CONSTRAINT bookmark_share_bookmark_id_fk FOREIGN KEY (bookmark_id)
				REFERENCES bookmark(id) ON DELETE CASCADE
		) CHARACTER SET utf8mb4`,
	}

	ctx := context.Background()
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("failed to apply MySQL share migration: %w", err)
		}
	}

	return nil
}
