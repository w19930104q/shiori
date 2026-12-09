package api_v1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func createShareTestBookmark(t *testing.T, deps model.Dependencies, title, html string, ownerID *model.DBID) *model.BookmarkDTO {
	t.Helper()
	bookmark := testutil.GetValidBookmark()
	bookmark.Title = title
	bookmark.HTML = html
	bookmark.OwnerID = ownerID

	saved, err := deps.Database().SaveBookmarks(context.Background(), true, *bookmark)
	require.NoError(t, err)
	require.Len(t, saved, 1)
	return &saved[0]
}

func decodeSharePaginated(t *testing.T, body []byte) struct {
	Items []model.ShareDTO `json:"items"`
	Total int              `json:"total"`
} {
	t.Helper()
	var response struct {
		Items []model.ShareDTO `json:"items"`
		Total int              `json:"total"`
	}
	require.NoError(t, json.Unmarshal(body, &response))
	return response
}

func TestShareManagementAuthorizationAndLifecycle(t *testing.T) {
	logger := logrus.New()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, context.Background(), logger)

	ownerID := model.DBID(200)
	ownerAccount := &model.AccountDTO{ID: ownerID, Username: "share-owner", Owner: model.Ptr(false)}
	otherAccount := &model.AccountDTO{ID: 300, Username: "other-user", Owner: model.Ptr(false)}
	adminAccount := &model.AccountDTO{ID: 100, Username: "share-admin", Owner: model.Ptr(true)}

	bookmark := createShareTestBookmark(t, deps, "Owned Shared Article", "<h1>owned article</h1>", &ownerID)
	bookmarkPath := fmt.Sprintf("/api/v1/bookmarks/%d/shares", bookmark.ID)

	t.Run("bookmark owner can create password and expiry share", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost, bookmarkPath)
		testutil.WithAccount(ownerAccount)(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", bookmark.ID))(c)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{"password":"correct-horse","expires_in_seconds":3600}`)(c)
		HandleCreateBookmarkShare(deps, c)

		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var share model.ShareDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &share))
		require.NotEmpty(t, share.ID)
		require.NotEmpty(t, share.Token)
		require.True(t, share.HasPassword)
		require.NotNil(t, share.ExpiresAt)
		require.True(t, share.Active)
		require.Contains(t, share.URL, "/s/"+share.Token)
		require.Equal(t, bookmark.Title, share.BookmarkTitle)
	})

	t.Run("unrelated logged in user cannot create share", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost, bookmarkPath)
		testutil.WithAccount(otherAccount)(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", bookmark.ID))(c)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{"password":"secret"}`)(c)
		HandleCreateBookmarkShare(deps, c)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("bookmark owner can list shares", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, bookmarkPath)
		testutil.WithAccount(ownerAccount)(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", bookmark.ID))(c)
		HandleListBookmarkShares(deps, c)

		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		response := decodeSharePaginated(t, w.Body.Bytes())
		require.GreaterOrEqual(t, response.Total, 1)
		require.NotEmpty(t, response.Items[0].URL)
	})

	shares, err := deps.Domains().Shares().ListShares(context.Background(), model.DBListSharesOptions{
		BookmarkID: bookmark.ID,
	})
	require.NoError(t, err)
	require.NotEmpty(t, shares)
	shareID := shares[0].ID

	t.Run("other user cannot revoke owner share", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodDelete,
			fmt.Sprintf("/api/v1/bookmarks/%d/shares/%d", bookmark.ID, shareID))
		testutil.WithAccount(otherAccount)(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", bookmark.ID))(c)
		testutil.WithRequestPathValue("shareId", fmt.Sprintf("%d", shareID))(c)
		HandleRevokeBookmarkShare(deps, c)

		require.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("admin can revoke any share by global id route", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodDelete,
			fmt.Sprintf("/api/v1/shares/%d", shareID))
		testutil.WithAccount(adminAccount)(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", shareID))(c)
		HandleRevokeShare(deps, c)

		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var revoked model.ShareDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &revoked))
		require.False(t, revoked.Active)
		require.NotNil(t, revoked.RevokedAt)
	})

	t.Run("revoked share is absent from active listing", func(t *testing.T) {
		activeShares, err := deps.Domains().Shares().ListShares(context.Background(), model.DBListSharesOptions{
			BookmarkID: bookmark.ID,
			ActiveOnly: true,
		})
		require.NoError(t, err)
		for _, share := range activeShares {
			require.NotEqual(t, shareID, share.ID)
		}
	})
}

func TestShareCreateValidation(t *testing.T) {
	logger := logrus.New()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, context.Background(), logger)
	bookmark := createShareTestBookmark(t, deps, "Validation Bookmark", "<p>ok</p>", nil)

	t.Run("invalid expiry", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost,
			fmt.Sprintf("/api/v1/bookmarks/%d/shares", bookmark.ID))
		testutil.WithFakeAdmin()(c)
		testutil.WithRequestPathValue("id", fmt.Sprintf("%d", bookmark.ID))(c)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{"expires_in_seconds":-10}`)(c)
		HandleCreateBookmarkShare(deps, c)

		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("unknown bookmark", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost, "/api/v1/bookmarks/99999/shares")
		testutil.WithFakeAdmin()(c)
		testutil.WithRequestPathValue("id", "99999")(c)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{}`)(c)
		HandleCreateBookmarkShare(deps, c)

		require.Equal(t, http.StatusNotFound, w.Code)
	})
}
