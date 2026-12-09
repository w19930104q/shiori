package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/huandu/go-sqlbuilder"
)

type bookmarkTagRow struct {
	BookmarkID int    `db:"bookmark_id"`
	ID         int    `db:"id"`
	Name       string `db:"name"`
}

// GetBookmarksByURLs fetches all bookmarks whose URL matches one of the
// submitted URLs. Existing content is included so import merges do not clear it.
func (db *dbbase) GetBookmarksByURLs(ctx context.Context, urls []string) (map[string]model.BookmarkDTO, error) {
	result := make(map[string]model.BookmarkDTO, len(urls))
	if len(urls) == 0 {
		return result, nil
	}

	args := make([]any, len(urls))
	for i, url := range urls {
		args[i] = url
	}

	bookmarkColumns := []string{
		"id",
		"url",
		"title",
		"excerpt",
		"author",
		"public",
		"created_at",
		"modified_at",
		"has_content",
	}

	bookmarkSB := db.Flavor().NewSelectBuilder()
	bookmarkSB.From("bookmark")
	bookmarkSB.Where(bookmarkSB.In("url", args...))

	if db.Flavor() == sqlbuilder.SQLite {
		bookmarkSB.Select(
			"id",
			"url",
			"title",
			"excerpt",
			"author",
			"public",
			"created_at",
			"modified_at",
			"has_content",
			"bookmark_content.content AS content",
			"bookmark_content.html AS html",
		)
		bookmarkSB.JoinWithOption(sqlbuilder.LeftJoin, "bookmark_content", "bookmark_content.docid = bookmark.id")
	} else {
		bookmarkSB.Select(append(append([]string{}, bookmarkColumns...), "content", "html")...)
	}

	bookmarkQuery, bookmarkArgs := bookmarkSB.Build()
	bookmarkQuery = db.ReaderDB().Rebind(bookmarkQuery)

	bookmarks := []model.BookmarkDTO{}
	if err := db.ReaderDB().SelectContext(ctx, &bookmarks, bookmarkQuery, bookmarkArgs...); err != nil {
		return nil, fmt.Errorf("failed to fetch bookmarks by URL: %w", err)
	}

	if len(bookmarks) == 0 {
		return result, nil
	}

	bookmarkIDs := make([]any, 0, len(bookmarks))
	urlByID := make(map[int]string, len(bookmarks))
	for _, bookmark := range bookmarks {
		bookmarkIDs = append(bookmarkIDs, bookmark.ID)
		urlByID[bookmark.ID] = bookmark.URL
		bookmark.Tags = []model.TagDTO{}
		result[bookmark.URL] = bookmark
	}

	tagSB := db.Flavor().NewSelectBuilder()
	tagSB.Select("bt.bookmark_id", "t.id", "t.name")
	tagSB.From("bookmark_tag bt")
	tagSB.JoinWithOption(sqlbuilder.InnerJoin, "tag t", "t.id = bt.tag_id")
	tagSB.Where(tagSB.In("bt.bookmark_id", bookmarkIDs...))
	tagSB.OrderBy("bt.bookmark_id", "t.name")

	tagQuery, tagArgs := tagSB.Build()
	tagQuery = db.ReaderDB().Rebind(tagQuery)

	tagRows := []bookmarkTagRow{}
	if err := db.ReaderDB().SelectContext(ctx, &tagRows, tagQuery, tagArgs...); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to fetch bookmark tags by URL: %w", err)
	}

	for _, row := range tagRows {
		bookmarkURL, ok := urlByID[row.BookmarkID]
		if !ok {
			continue
		}
		bookmark := result[bookmarkURL]
		bookmark.Tags = append(bookmark.Tags, model.TagDTO{Tag: model.Tag{ID: row.ID, Name: row.Name}})
		result[bookmark.URL] = bookmark
	}

	return result, nil
}
