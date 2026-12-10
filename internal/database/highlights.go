package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/jmoiron/sqlx"
)

const highlightColumns = `id, bookmark_id, text, anchor_text, prefix, suffix,
	paragraph_text, paragraph_hash, start_offset, end_offset, location_label,
	anchor_hash, status, created_at`

func scanHighlights(rows *sql.Rows) ([]model.Highlight, error) {
	highlights := make([]model.Highlight, 0)
	for rows.Next() {
		var highlight model.Highlight
		if err := rows.Scan(
			&highlight.ID,
			&highlight.BookmarkID,
			&highlight.Text,
			&highlight.Anchor.Text,
			&highlight.Anchor.Prefix,
			&highlight.Anchor.Suffix,
			&highlight.Anchor.ParagraphText,
			&highlight.Anchor.ParagraphHash,
			&highlight.Anchor.StartOffset,
			&highlight.Anchor.EndOffset,
			&highlight.Anchor.LocationLabel,
			&highlight.AnchorHash,
			&highlight.Status,
			&highlight.CreatedAt,
		); err != nil {
			return nil, err
		}
		highlights = append(highlights, highlight)
	}
	return highlights, rows.Err()
}

func scanHighlight(row interface {
	Scan(dest ...any) error
}) (model.Highlight, error) {
	var highlight model.Highlight
	err := row.Scan(
		&highlight.ID,
		&highlight.BookmarkID,
		&highlight.Text,
		&highlight.Anchor.Text,
		&highlight.Anchor.Prefix,
		&highlight.Anchor.Suffix,
		&highlight.Anchor.ParagraphText,
		&highlight.Anchor.ParagraphHash,
		&highlight.Anchor.StartOffset,
		&highlight.Anchor.EndOffset,
		&highlight.Anchor.LocationLabel,
		&highlight.AnchorHash,
		&highlight.Status,
		&highlight.CreatedAt,
	)
	return highlight, err
}

func isHighlightUniqueError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint failed") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "duplicate key value") ||
		strings.Contains(message, "bookmark_highlight_anchor_unique")
}

func isHighlightNotFoundError(err error) bool {
	return errors.Is(err, model.ErrNotFound) ||
		strings.Contains(strings.ToLower(err.Error()), "no rows in result set")
}

func createHighlightSQLite(ctx context.Context, db *SQLiteDatabase, highlight model.Highlight) (*model.Highlight, error) {
	var saved model.Highlight
	err := db.withTxRetry(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO bookmark_highlight(
			bookmark_id, text, anchor_text, prefix, suffix, paragraph_text,
			paragraph_hash, start_offset, end_offset, location_label,
			anchor_hash, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			highlight.BookmarkID, highlight.Text, highlight.Anchor.Text,
			highlight.Anchor.Prefix, highlight.Anchor.Suffix,
			highlight.Anchor.ParagraphText, highlight.Anchor.ParagraphHash,
			highlight.Anchor.StartOffset, highlight.Anchor.EndOffset,
			highlight.Anchor.LocationLabel, highlight.AnchorHash,
			highlight.Status, highlight.CreatedAt)
		if err != nil {
			if isHighlightUniqueError(err) {
				row := tx.QueryRowxContext(ctx,
					`SELECT `+highlightColumns+` FROM bookmark_highlight
						WHERE bookmark_id = ? AND anchor_hash = ?`,
					highlight.BookmarkID, highlight.AnchorHash)
				var scanErr error
				saved, scanErr = scanHighlight(row)
				if isHighlightNotFoundError(scanErr) {
					return ErrAlreadyExists
				}
				return scanErr
			}
			return err
		}

		id, err := tx.LastInsertId()
		if err != nil {
			return err
		}
		row := tx.QueryRowxContext(ctx,
			`SELECT `+highlightColumns+` FROM bookmark_highlight WHERE id = ?`, id)
		var scanErr error
		saved, scanErr = scanHighlight(row)
		return scanErr
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (db *SQLiteDatabase) CreateBookmarkHighlight(ctx context.Context, highlight model.Highlight) (*model.Highlight, error) {
	return createHighlightSQLite(ctx, db, highlight)
}

func (db *SQLiteDatabase) GetBookmarkHighlights(ctx context.Context, bookmarkID int) ([]model.Highlight, error) {
	rows, err := db.ReaderDB().QueryContext(ctx,
		`SELECT `+highlightColumns+` FROM bookmark_highlight
			WHERE bookmark_id = ? ORDER BY created_at, id`, bookmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanHighlights(rows)
}

func (db *SQLiteDatabase) UpdateBookmarkHighlightStatus(ctx context.Context, bookmarkID int, items ...model.HighlightStatusItem) error {
	return db.withTxRetry(ctx, func(tx *sqlx.Tx) error {
		for _, item := range items {
			result, err := tx.ExecContext(ctx,
				`UPDATE bookmark_highlight SET status = ?
					WHERE bookmark_id = ? AND id = ?`,
				item.Status, bookmarkID, item.ID)
			if err != nil {
				return err
			}
			if rows, err := result.RowsAffected(); err != nil {
				return err
			} else if rows == 0 {
				return model.ErrNotFound
			}
		}
		return nil
	})
}

func (db *SQLiteDatabase) DeleteBookmarkHighlight(ctx context.Context, bookmarkID, highlightID int) error {
	return db.withTxRetry(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx,
			`DELETE FROM bookmark_highlight WHERE bookmark_id = ? AND id = ?`,
			bookmarkID, highlightID)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 0 {
			return model.ErrNotFound
		}
		return nil
	})
}

func createHighlightMySQL(ctx context.Context, db *MySQLDatabase, highlight model.Highlight) (*model.Highlight, error) {
	var saved model.Highlight
	err := db.withTx(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO bookmark_highlight(
			bookmark_id, text, anchor_text, prefix, suffix, paragraph_text,
			paragraph_hash, start_offset, end_offset, location_label,
			anchor_hash, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE id = LAST_INSERT_ID(id)`,
			highlight.BookmarkID, highlight.Text, highlight.Anchor.Text,
			highlight.Anchor.Prefix, highlight.Anchor.Suffix,
			highlight.Anchor.ParagraphText, highlight.Anchor.ParagraphHash,
			highlight.Anchor.StartOffset, highlight.Anchor.EndOffset,
			highlight.Anchor.LocationLabel, highlight.AnchorHash,
			highlight.Status, highlight.CreatedAt)
		if err != nil {
			return err
		}

		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		row := tx.QueryRowxContext(ctx,
			`SELECT `+highlightColumns+` FROM bookmark_highlight WHERE id = ?`, id)
		var scanErr error
		saved, scanErr = scanHighlight(row)
		return scanErr
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (db *MySQLDatabase) CreateBookmarkHighlight(ctx context.Context, highlight model.Highlight) (*model.Highlight, error) {
	return createHighlightMySQL(ctx, db, highlight)
}

func (db *MySQLDatabase) GetBookmarkHighlights(ctx context.Context, bookmarkID int) ([]model.Highlight, error) {
	rows, err := db.ReaderDB().QueryContext(ctx,
		`SELECT `+highlightColumns+` FROM bookmark_highlight
			WHERE bookmark_id = ? ORDER BY created_at, id`, bookmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanHighlights(rows)
}

func (db *MySQLDatabase) UpdateBookmarkHighlightStatus(ctx context.Context, bookmarkID int, items ...model.HighlightStatusItem) error {
	return db.withTx(ctx, func(tx *sqlx.Tx) error {
		for _, item := range items {
			result, err := tx.ExecContext(ctx,
				`UPDATE bookmark_highlight SET status = ?
					WHERE bookmark_id = ? AND id = ?`,
				item.Status, bookmarkID, item.ID)
			if err != nil {
				return err
			}
			if rows, err := result.RowsAffected(); err != nil {
				return err
			} else if rows == 0 {
				return model.ErrNotFound
			}
		}
		return nil
	})
}

func (db *MySQLDatabase) DeleteBookmarkHighlight(ctx context.Context, bookmarkID, highlightID int) error {
	return db.withTx(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx,
			`DELETE FROM bookmark_highlight WHERE bookmark_id = ? AND id = ?`,
			bookmarkID, highlightID)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 0 {
			return model.ErrNotFound
		}
		return nil
	})
}

func createHighlightPostgres(ctx context.Context, db *PGDatabase, highlight model.Highlight) (*model.Highlight, error) {
	var saved model.Highlight
	err := db.withTx(ctx, func(tx *sqlx.Tx) error {
		sqlRow := tx.QueryRowContext(ctx, `INSERT INTO bookmark_highlight(
			bookmark_id, text, anchor_text, prefix, suffix, paragraph_text,
			paragraph_hash, start_offset, end_offset, location_label,
			anchor_hash, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (bookmark_id, anchor_hash) DO NOTHING
			RETURNING `+highlightColumns,
			highlight.BookmarkID, highlight.Text, highlight.Anchor.Text,
			highlight.Anchor.Prefix, highlight.Anchor.Suffix,
			highlight.Anchor.ParagraphText, highlight.Anchor.ParagraphHash,
			highlight.Anchor.StartOffset, highlight.Anchor.EndOffset,
			highlight.Anchor.LocationLabel, highlight.AnchorHash,
			highlight.Status, highlight.CreatedAt)
		var err error
		saved, err = scanHighlight(sqlRow)
		if isHighlightNotFoundError(err) {
			existingRow := tx.QueryRowxContext(ctx,
				`SELECT `+highlightColumns+` FROM bookmark_highlight
					WHERE bookmark_id = $1 AND anchor_hash = $2`,
				highlight.BookmarkID, highlight.AnchorHash)
			saved, err = scanHighlight(existingRow)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (db *PGDatabase) CreateBookmarkHighlight(ctx context.Context, highlight model.Highlight) (*model.Highlight, error) {
	return createHighlightPostgres(ctx, db, highlight)
}

func (db *PGDatabase) GetBookmarkHighlights(ctx context.Context, bookmarkID int) ([]model.Highlight, error) {
	rows, err := db.ReaderDB().QueryContext(ctx,
		`SELECT `+highlightColumns+` FROM bookmark_highlight
			WHERE bookmark_id = $1 ORDER BY created_at, id`, bookmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanHighlights(rows)
}

func (db *PGDatabase) UpdateBookmarkHighlightStatus(ctx context.Context, bookmarkID int, items ...model.HighlightStatusItem) error {
	return db.withTx(ctx, func(tx *sqlx.Tx) error {
		for index, item := range items {
			result, err := tx.ExecContext(ctx,
				`UPDATE bookmark_highlight SET status = $1
					WHERE bookmark_id = $2 AND id = $3`,
				item.Status, bookmarkID, item.ID)
			if err != nil {
				return err
			}
			if rows, err := result.RowsAffected(); err != nil {
				return err
			} else if rows == 0 {
				return fmt.Errorf("%w at index %d", model.ErrNotFound, index)
			}
		}
		return nil
	})
}

func (db *PGDatabase) DeleteBookmarkHighlight(ctx context.Context, bookmarkID, highlightID int) error {
	return db.withTx(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx,
			`DELETE FROM bookmark_highlight WHERE bookmark_id = $1 AND id = $2`,
			bookmarkID, highlightID)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 0 {
			return model.ErrNotFound
		}
		return nil
	})
}
