package api_v1

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestBookmarkHighlightHandlers(t *testing.T) {
	ctx := context.Background()
	logger := logrus.New()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

	bookmark := testutil.GetValidBookmark()
	saved, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
	require.NoError(t, err)
	bookmarkID := saved[0].ID

	anchor := model.HighlightAnchor{
		Text:          "important text",
		ParagraphText: "this contains important text",
		ParagraphHash: "paragraph-hash",
		StartOffset:   16,
		EndOffset:     30,
		LocationLabel: "p",
	}
	created, err := deps.Domains().Bookmarks().CreateHighlight(ctx, model.Highlight{
		BookmarkID: bookmarkID,
		Text:       anchor.Text,
		Anchor:     anchor,
	})
	require.NoError(t, err)

	t.Run("lists highlights", func(t *testing.T) {
		w := testutil.PerformRequest(
			deps,
			HandleListBookmarkHighlights,
			http.MethodGet,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights", bookmarkID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
		)
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), "important text")
	})

	t.Run("creates duplicate selection once", func(t *testing.T) {
		payload := `{"text":"important text","anchor":{"text":"important text","paragraphText":"this contains important text","paragraphHash":"paragraph-hash","startOffset":16,"endOffset":30,"locationLabel":"p"}}`
		w := testutil.PerformRequest(
			deps,
			HandleCreateBookmarkHighlight,
			http.MethodPost,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights", bookmarkID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusCreated, w.Code)

		highlights, listErr := deps.Domains().Bookmarks().GetHighlights(ctx, bookmarkID)
		require.NoError(t, listErr)
		require.Len(t, highlights, 1)
		require.Equal(t, created.ID, highlights[0].ID)
	})

	t.Run("marks invalid and exports text", func(t *testing.T) {
		payload := fmt.Sprintf(`{"highlights":[{"id":%d,"status":"invalid"}]}`, created.ID)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkHighlightStatuses,
			http.MethodPatch,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights/status", bookmarkID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusOK, w.Code)

		exportResponse := testutil.PerformRequest(
			deps,
			HandleExportBookmarkHighlights,
			http.MethodGet,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights/export", bookmarkID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
		)
		require.Equal(t, http.StatusOK, exportResponse.Code)
		require.Contains(t, exportResponse.Body.String(), "[invalid] p")
		require.Contains(t, exportResponse.Body.String(), "important text")
	})

	t.Run("rejects invalid status", func(t *testing.T) {
		payload := fmt.Sprintf(`{"highlights":[{"id":%d,"status":"unknown"}]}`, created.ID)
		w := testutil.PerformRequest(
			deps,
			HandleUpdateBookmarkHighlightStatuses,
			http.MethodPatch,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights/status", bookmarkID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
			testutil.WithBody(payload),
		)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("deletes highlight", func(t *testing.T) {
		w := testutil.PerformRequest(
			deps,
			HandleDeleteBookmarkHighlight,
			http.MethodDelete,
			fmt.Sprintf("/api/v1/bookmarks/%d/highlights/%d", bookmarkID, created.ID),
			testutil.WithFakeUser(),
			testutil.WithRequestPathValue("id", fmt.Sprint(bookmarkID)),
			testutil.WithRequestPathValue("highlightId", fmt.Sprint(created.ID)),
		)
		require.Equal(t, http.StatusOK, w.Code)

		highlights, listErr := deps.Domains().Bookmarks().GetHighlights(ctx, bookmarkID)
		require.NoError(t, listErr)
		require.Empty(t, highlights)
	})
}
