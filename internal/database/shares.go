package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-shiori/shiori/internal/model"
)

const shareColumns = `id, token, bookmark_id, owner_id, password_hash,
	expires_at, revoked_at, created_at, updated_at`

// CreateShare inserts a share and returns the persisted row.
func (db *dbbase) CreateShare(ctx context.Context, share *model.Share) (*model.Share, error) {
	if share == nil {
		return nil, fmt.Errorf("share must not be nil")
	}

	now := time.Now().UTC().Format(model.DatabaseDateFormat)
	if share.CreatedAt == "" {
		share.CreatedAt = now
	}
	share.UpdatedAt = now

	query := db.WriterDB().Rebind(`
		INSERT INTO bookmark_share
			(token, bookmark_id, owner_id, password_hash, expires_at, revoked_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)

	if _, err := db.WriterDB().ExecContext(ctx, query,
		share.Token,
		share.BookmarkID,
		share.OwnerID,
		share.PasswordHash,
		share.ExpiresAt,
		share.RevokedAt,
		share.CreatedAt,
		share.UpdatedAt,
	); err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: bookmark_share.token") ||
			strings.Contains(err.Error(), "Duplicate entry") && strings.Contains(err.Error(), "bookmark_share_token") {
			return nil, ErrAlreadyExists
		}
		return nil, fmt.Errorf("failed to create share: %w", err)
	}

	created, exists, err := db.GetShareByToken(ctx, share.Token)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("created share was not found")
	}
	return created, nil
}

// GetShareByID fetches a share by primary key.
func (db *dbbase) GetShareByID(ctx context.Context, id int64) (*model.Share, bool, error) {
	query := db.ReaderDB().Rebind(`SELECT ` + shareColumns + ` FROM bookmark_share WHERE id = ?`)

	var share model.Share
	err := db.ReaderDB().GetContext(ctx, &share, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("failed to get share by ID: %w", err)
	}
	return &share, true, nil
}

// GetShareByToken fetches a share by its public token.
func (db *dbbase) GetShareByToken(ctx context.Context, token string) (*model.Share, bool, error) {
	query := db.ReaderDB().Rebind(`SELECT ` + shareColumns + ` FROM bookmark_share WHERE token = ?`)

	var share model.Share
	err := db.ReaderDB().GetContext(ctx, &share, query, token)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("failed to get share by token: %w", err)
	}
	return &share, true, nil
}

// ListShares lists shares with stable newest-first ordering and bounded pagination.
func (db *dbbase) ListShares(ctx context.Context, opts model.DBListSharesOptions) ([]model.Share, error) {
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 6)

	if opts.BookmarkID > 0 {
		conditions = append(conditions, "bookmark_id = ?")
		args = append(args, opts.BookmarkID)
	}
	if opts.OwnerID != nil && *opts.OwnerID > 0 {
		conditions = append(conditions, "owner_id = ?")
		args = append(args, *opts.OwnerID)
	}
	if opts.ActiveOnly {
		conditions = append(conditions, "revoked_at IS NULL")
		conditions = append(conditions, "(expires_at IS NULL OR expires_at > ?)")
		args = append(args, time.Now().UTC().Format(model.DatabaseDateFormat))
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	query := `SELECT ` + shareColumns + ` FROM bookmark_share`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, ` AND `)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	query = db.ReaderDB().Rebind(query)

	var shares []model.Share
	if err := db.ReaderDB().SelectContext(ctx, &shares, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list shares: %w", err)
	}
	return shares, nil
}

// RevokeShare performs the atomic state transition that makes a share immediately invalid.
func (db *dbbase) RevokeShare(ctx context.Context, id int64) (bool, error) {
	now := time.Now().UTC().Format(model.DatabaseDateFormat)
	query := db.WriterDB().Rebind(`
		UPDATE bookmark_share
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL`)

	result, err := db.WriterDB().ExecContext(ctx, query, now, now, id)
	if err != nil {
		return false, fmt.Errorf("failed to revoke share: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read revoke result: %w", err)
	}
	return rowsAffected == 1, nil
}
