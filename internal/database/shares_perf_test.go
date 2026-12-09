package database

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/stretchr/testify/require"
)

// TestShareOperationsAt100kScale verifies the indexed token and primary-key
// paths remain fast when 100,000 share records already exist. The bulk seed is
// not measured; only the individual create and revoke operations are.
func TestShareOperationsAt100kScale(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 100k share scale test in short mode")
	}

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "shiori-perf.db")
	db, err := OpenSQLiteDatabase(ctx, dbPath)
	require.NoError(t, err)
	require.NoError(t, db.Migrate(ctx))

	bookmarks, err := db.SaveBookmarks(ctx, true, model.BookmarkDTO{
		Bookmark: model.Bookmark{
			URL:   "https://example.com/share-performance",
			Title: "Share Performance Bookmark",
		},
	})
	require.NoError(t, err)
	require.Len(t, bookmarks, 1)
	bookmarkID := bookmarks[0].ID

	now := time.Now().UTC().Format(model.DatabaseDateFormat)
	tx, err := db.WriterDB().BeginTxx(ctx, nil)
	require.NoError(t, err)

	stmt, err := tx.PreparexContext(ctx, `
		INSERT INTO bookmark_share
			(token, bookmark_id, owner_id, password_hash, expires_at, revoked_at, created_at, updated_at)
		VALUES (?, ?, NULL, '', NULL, NULL, ?, ?)`)
	require.NoError(t, err)

	const seedCount = 100_000
	for i := 0; i < seedCount; i++ {
		token := fmt.Sprintf("seed-%032d", i)
		_, err := stmt.ExecContext(ctx, token, bookmarkID, now, now)
		require.NoError(t, err)
	}
	require.NoError(t, stmt.Close())
	require.NoError(t, tx.Commit())

	start := time.Now()
	created, err := db.CreateShare(ctx, &model.Share{
		Token:      fmt.Sprintf("measured-create-%d", time.Now().UnixNano()),
		BookmarkID: bookmarkID,
	})
	createElapsed := time.Since(start)
	require.NoError(t, err)
	require.NotNil(t, created)
	t.Logf("create share among %d records took %s", seedCount, createElapsed)
	require.Less(t, createElapsed, time.Second, "create share exceeded 1s at 100k records")

	start = time.Now()
	changed, err := db.RevokeShare(ctx, created.ID)
	revokeElapsed := time.Since(start)
	require.NoError(t, err)
	require.True(t, changed)
	t.Logf("revoke share among %d records took %s", seedCount, revokeElapsed)
	require.Less(t, revokeElapsed, time.Second, "revoke share exceeded 1s at 100k records")
}
