package database

import (
	"context"
	"testing"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/stretchr/testify/require"
)

func TestGetBookmarksByURLs(t *testing.T) {
	ctx := context.Background()
	db, err := sqliteTestDatabaseFactory(t, ctx)
	require.NoError(t, err)

	bookmark := model.BookmarkDTO{
		Bookmark: model.Bookmark{
			URL:   "https://example.com/bookmark",
			Title: "Bookmark",
			HTML:  "<p>cached</p>",
		},
		Tags: []model.TagDTO{{Tag: model.Tag{Name: "imported"}}},
	}

	saved, err := db.SaveBookmarks(ctx, true, bookmark)
	require.NoError(t, err)
	require.Len(t, saved, 1)

	result, err := db.GetBookmarksByURLs(ctx, []string{
		"https://example.com/bookmark",
		"https://example.com/missing",
	})
	require.NoError(t, err)
	require.Len(t, result, 1)

	loaded := result["https://example.com/bookmark"]
	require.Equal(t, saved[0].ID, loaded.ID)
	require.Equal(t, "<p>cached</p>", loaded.HTML)
	require.Len(t, loaded.Tags, 1)
	require.Equal(t, "imported", loaded.Tags[0].Name)
}
