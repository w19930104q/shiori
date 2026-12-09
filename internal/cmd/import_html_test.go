package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-shiori/shiori/internal/database"
	"github.com/go-shiori/shiori/internal/model"
	"github.com/stretchr/testify/require"
)

func openImportTestDatabase(t *testing.T) model.DB {
	t.Helper()

	tmpDir := t.TempDir()
	db, err := database.OpenSQLiteDatabase(context.Background(), filepath.Join(tmpDir, "shiori.db"))
	require.NoError(t, err)
	require.NoError(t, db.Migrate(context.Background()))

	t.Cleanup(func() {
		require.NoError(t, db.WriterDB().Close())
		require.NoError(t, db.ReaderDB().Close())
	})

	return db
}

func TestImportBookmarksFromHTMLMergesExistingBookmarksAndSkipsFailures(t *testing.T) {
	ctx := context.Background()
	db := openImportTestDatabase(t)

	existing := model.BookmarkDTO{
		Bookmark: model.Bookmark{
			URL:   "https://example.com/article",
			Title: "Short",
		},
		Tags: []model.TagDTO{{Tag: model.Tag{Name: "existing"}}},
	}
	saved, err := db.SaveBookmarks(ctx, true, existing)
	require.NoError(t, err)
	saved[0].Excerpt = "Keep this excerpt"
	saved[0].HTML = "<p>Keep cached content</p>"
	_, err = db.SaveBookmarks(ctx, false, saved[0])
	require.NoError(t, err)

	htmlFile := strings.NewReader(`<!doctype html>
<html><body><dl>
  <dt><h3>Reading</h3><dl>
    <dt><a href="https://example.com/article?utm_source=newsletter" tags="imported, Existing" add_date="1">The complete article title</a></dt>
    <dt><a href="https://example.com/new" tags="new">New bookmark</a></dt>
    <dt><a href="not-a-url" tags="bad">Invalid bookmark</a></dt>
    <dt><a href="https://example.com/bad-date" add_date="not-a-time">Invalid date</a></dt>
  </dl></dt>
</dl></body></html>`)

	progressCalls := 0
	report, err := ImportBookmarksFromHTML(ctx, db, htmlFile, htmlImportOptions{
		GenerateTags: true,
		BatchSize:    2,
		Progress: func(processed, total, created, merged int) {
			progressCalls++
			require.Equal(t, total, processed)
			require.LessOrEqual(t, created+merged, processed)
		},
	})
	require.NoError(t, err)
	require.Greater(t, progressCalls, 0)

	require.Equal(t, 4, report.Total)
	require.Equal(t, 1, report.Created)
	require.Equal(t, 1, report.Merged)
	require.Equal(t, 2, report.Failed)
	require.Len(t, report.Failures, 2)
	require.Contains(t, report.Failures[0].Reason, "invalid URL")
	require.Contains(t, report.Failures[1].Reason, "invalid bookmark date")

	bookmarks, err := db.GetBookmarks(ctx, model.DBGetBookmarksOptions{})
	require.NoError(t, err)
	require.Len(t, bookmarks, 2)

	merged, exists, err := db.GetBookmark(ctx, saved[0].ID, "")
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, "The complete article title", merged.Title)
	require.Equal(t, "https://example.com/article", merged.URL)
	require.Equal(t, "Keep this excerpt", merged.Excerpt)
	require.Equal(t, "<p>Keep cached content</p>", merged.HTML)
	require.ElementsMatch(t, []string{"existing", "imported", "reading"}, tagNames(merged.Tags))

	created, exists, err := db.GetBookmark(ctx, 0, "https://example.com/new")
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, "New bookmark", created.Title)
	require.ElementsMatch(t, []string{"new", "reading"}, tagNames(created.Tags))
}

func TestImportBookmarksFromHTMLMergesDuplicatesInsideFileAndIsRetryable(t *testing.T) {
	ctx := context.Background()
	db := openImportTestDatabase(t)

	htmlFile := strings.NewReader(`<dl>
  <dt><a href="https://example.com/same?utm_source=one" tags="first" add_date="1">Short</a></dt>
  <dt><a href="https://example.com/same?utm_source=two" tags="second" add_date="2">The much longer title</a></dt>
</dl>`)

	first, err := ImportBookmarksFromHTML(ctx, db, htmlFile, htmlImportOptions{BatchSize: 10})
	require.NoError(t, err)
	require.Equal(t, 1, first.Created)
	require.Equal(t, 0, first.Merged)
	require.Equal(t, 1, first.DuplicateInFile)

	_, err = htmlFile.Seek(0, 0)
	require.NoError(t, err)

	second, err := ImportBookmarksFromHTML(ctx, db, htmlFile, htmlImportOptions{BatchSize: 10})
	require.NoError(t, err)
	require.Equal(t, 0, second.Created)
	require.Equal(t, 1, second.Merged)
	require.Equal(t, 1, second.DuplicateInFile)

	bookmarks, err := db.GetBookmarks(ctx, model.DBGetBookmarksOptions{})
	require.NoError(t, err)
	require.Len(t, bookmarks, 1)
	require.Equal(t, "The much longer title", bookmarks[0].Title)
	require.ElementsMatch(t, []string{"first", "second"}, tagNames(bookmarks[0].Tags))
}

func TestImportBookmarksFromHTMLMergesDuplicatesAcrossBatches(t *testing.T) {
	ctx := context.Background()
	db := openImportTestDatabase(t)

	htmlFile := strings.NewReader(`<dl>
  <dt><a href="https://example.com/first" add_date="1">First</a></dt>
  <dt><a href="https://example.com/second" add_date="2">Second</a></dt>
  <dt><a href="https://example.com/first" add_date="3" tags="later">The longer first title</a></dt>
</dl>`)

	report, err := ImportBookmarksFromHTML(ctx, db, htmlFile, htmlImportOptions{BatchSize: 2})
	require.NoError(t, err)
	require.Equal(t, 2, report.Created)
	require.Equal(t, 0, report.Merged)
	require.Equal(t, 1, report.DuplicateInFile)

	bookmarks, err := db.GetBookmarks(ctx, model.DBGetBookmarksOptions{})
	require.NoError(t, err)
	require.Len(t, bookmarks, 2)

	first, exists, err := db.GetBookmark(ctx, 0, "https://example.com/first")
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, "The longer first title", first.Title)
	require.ElementsMatch(t, []string{"later"}, tagNames(first.Tags))
}

func TestImportBookmarksFromHTMLUsesNearestFolderAsTag(t *testing.T) {
	ctx := context.Background()
	db := openImportTestDatabase(t)

	htmlFile := strings.NewReader(`<dl>
  <dt><h3>Top</h3><dl>
    <dt><h3>Child</h3><dl>
      <dt><a href="https://example.com/child" add_date="1">Child bookmark</a></dt>
    </dl></dt>
    <dt><a href="https://example.com/top" add_date="2">Top bookmark</a></dt>
  </dl></dt>
</dl>`)

	report, err := ImportBookmarksFromHTML(ctx, db, htmlFile, htmlImportOptions{GenerateTags: true})
	require.NoError(t, err)
	require.Equal(t, 2, report.Created)

	child, exists, err := db.GetBookmark(ctx, 0, "https://example.com/child")
	require.NoError(t, err)
	require.True(t, exists)
	require.ElementsMatch(t, []string{"child"}, tagNames(child.Tags))

	top, exists, err := db.GetBookmark(ctx, 0, "https://example.com/top")
	require.NoError(t, err)
	require.True(t, exists)
	require.ElementsMatch(t, []string{"top"}, tagNames(top.Tags))
}

func TestImportBookmarksFromHTMLTenThousandEntries(t *testing.T) {
	ctx := context.Background()
	db := openImportTestDatabase(t)

	file, err := os.CreateTemp(t.TempDir(), "bookmarks-*.html")
	require.NoError(t, err)

	_, err = file.WriteString("<html><body><dl>")
	require.NoError(t, err)
	for i := 0; i < 10_000; i++ {
		_, err = fmt.Fprintf(file, `<dt><a href="https://example.com/%d?utm_source=test" tags="batch">Bookmark %05d</a></dt>`, i, i)
		require.NoError(t, err)
	}
	_, err = file.WriteString("</dl></body></html>")
	require.NoError(t, err)
	_, err = file.Seek(0, 0)
	require.NoError(t, err)

	progressCalls := 0
	report, err := ImportBookmarksFromHTML(ctx, db, file, htmlImportOptions{
		Progress: func(processed, total, created, merged int) {
			progressCalls++
			require.Equal(t, 10_000, total)
			require.Equal(t, processed, created+merged)
		},
	})
	require.NoError(t, err)
	require.Equal(t, 10_000, report.Total)
	require.Equal(t, 10_000, report.Created)
	require.Greater(t, progressCalls, 0)

	count, err := db.GetBookmarksCount(ctx, model.DBGetBookmarksOptions{})
	require.NoError(t, err)
	require.Equal(t, 10_000, count)

	require.NoError(t, file.Close())
}

func tagNames(tags []model.TagDTO) []string {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return names
}
