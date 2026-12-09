package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"go.etcd.io/bbolt"
)

func createPublicShareBookmark(t *testing.T, deps model.Dependencies, title, html string) *model.BookmarkDTO {
	t.Helper()
	bookmark := testutil.GetValidBookmark()
	bookmark.Title = title
	bookmark.HTML = html
	saved, err := deps.Database().SaveBookmarks(context.Background(), true, *bookmark)
	require.NoError(t, err)
	require.Len(t, saved, 1)
	return &saved[0]
}

func withShareCookie(token, value string) testutil.Option {
	return func(c model.WebContext) {
		c.Request().AddCookie(&http.Cookie{
			Name:  model.ShareAccessCookieName(token),
			Value: value,
		})
	}
}

func TestPublicSharePagePasswordExpiryAndRevocation(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

	sharedBookmark := createPublicShareBookmark(t, deps,
		"Public Shared Article Title",
		`<h1>Public Shared Article Title</h1><p>PUBLIC_SHARE_BODY_MARKER</p>`)
	otherBookmark := createPublicShareBookmark(t, deps,
		"Other Bookmark Secret Title",
		`<p>OTHER_BOOKMARK_BODY_MARKER</p>`)

	openShare, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: sharedBookmark.ID,
		OwnerID:    1,
	})
	require.NoError(t, err)

	t.Run("open share renders only its own archived readable content", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+openShare.Token)
		testutil.SetRequestPathValue(c, "token", openShare.Token)

		HandlePublicSharePage(deps, c)

		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		body := w.Body.String()
		require.Contains(t, body, sharedBookmark.Title)
		require.Contains(t, body, "/s/"+openShare.Token+"/content")
		require.NotContains(t, body, otherBookmark.Title)
		require.NotContains(t, body, "OTHER_BOOKMARK_BODY_MARKER")
		require.NotContains(t, body, "/api/v1")
		require.NotContains(t, body, "/bookmark/")
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

		contentCtx, contentW := testutil.NewTestWebContextWithMethod(http.MethodGet,
			"/s/"+openShare.Token+"/content")
		testutil.SetRequestPathValue(contentCtx, "token", openShare.Token)
		HandlePublicShareContent(deps, contentCtx)
		require.Equal(t, http.StatusOK, contentW.Code)
		require.Contains(t, contentW.Body.String(), "PUBLIC_SHARE_BODY_MARKER")
		require.NotContains(t, contentW.Body.String(), "OTHER_BOOKMARK_BODY_MARKER")
	})

	passwordShare, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: sharedBookmark.ID,
		OwnerID:    1,
		Password:   "share-password-123",
	})
	require.NoError(t, err)

	t.Run("password share requires password", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+passwordShare.Token)
		testutil.SetRequestPathValue(c, "token", passwordShare.Token)
		HandlePublicSharePage(deps, c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Contains(t, w.Body.String(), "访问密码")
	})

	t.Run("wrong password is explicitly rejected", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost,
			"/s/"+passwordShare.Token+"/unlock")
		testutil.SetRequestPathValue(c, "token", passwordShare.Token)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{"password":"wrong-password"}`)(c)
		HandlePublicShareUnlock(deps, c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		var payload map[string]string
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
		require.Contains(t, payload["Error"], "密码")
	})

	var accessCookie string
	t.Run("correct password issues httpOnly access cookie", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodPost,
			"/s/"+passwordShare.Token+"/unlock")
		testutil.SetRequestPathValue(c, "token", passwordShare.Token)
		testutil.WithHeader("Content-Type", "application/json")(c)
		testutil.WithBody(`{"password":"share-password-123"}`)(c)
		HandlePublicShareUnlock(deps, c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		cookies := w.Result().Cookies()
		require.Len(t, cookies, 1)
		require.Equal(t, model.ShareAccessCookieName(passwordShare.Token), cookies[0].Name)
		require.True(t, cookies[0].HttpOnly)
		accessCookie = cookies[0].Value
	})

	t.Run("cookie grants page and content access", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+passwordShare.Token)
		testutil.SetRequestPathValue(c, "token", passwordShare.Token)
		withShareCookie(passwordShare.Token, accessCookie)(c)
		HandlePublicSharePage(deps, c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), sharedBookmark.Title)

		contentCtx, contentW := testutil.NewTestWebContextWithMethod(http.MethodGet,
			"/s/"+passwordShare.Token+"/content")
		testutil.SetRequestPathValue(contentCtx, "token", passwordShare.Token)
		withShareCookie(passwordShare.Token, accessCookie)(contentCtx)
		HandlePublicShareContent(deps, contentCtx)
		require.Equal(t, http.StatusOK, contentW.Code)
		require.Contains(t, contentW.Body.String(), "PUBLIC_SHARE_BODY_MARKER")
	})

	t.Run("invalid cookie is treated as missing password", func(t *testing.T) {
		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+passwordShare.Token)
		testutil.SetRequestPathValue(c, "token", passwordShare.Token)
		withShareCookie(passwordShare.Token, "not-a-valid-jwt")(c)
		HandlePublicSharePage(deps, c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Contains(t, w.Body.String(), "访问密码")
	})

	t.Run("expired share is rejected", func(t *testing.T) {
		past := time.Now().UTC().Add(-time.Hour).Format(model.DatabaseDateFormat)
		expiredToken := fmt.Sprintf("expired-token-%d", time.Now().UnixNano())
		_, err := deps.Database().CreateShare(ctx, &model.Share{
			Token:      expiredToken,
			BookmarkID: sharedBookmark.ID,
			ExpiresAt:  &past,
		})
		require.NoError(t, err)

		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+expiredToken)
		testutil.SetRequestPathValue(c, "token", expiredToken)
		HandlePublicSharePage(deps, c)
		require.Equal(t, http.StatusGone, w.Code)
		require.Contains(t, w.Body.String(), "已过期")
	})

	t.Run("revoked open share is immediately rejected", func(t *testing.T) {
		_, err := deps.Domains().Shares().RevokeShare(ctx, openShare.ID)
		require.NoError(t, err)

		c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+openShare.Token)
		testutil.SetRequestPathValue(c, "token", openShare.Token)
		HandlePublicSharePage(deps, c)
		require.Equal(t, http.StatusGone, w.Code)
		require.Contains(t, w.Body.String(), "已失效")

		contentCtx, contentW := testutil.NewTestWebContextWithMethod(http.MethodGet,
			"/s/"+openShare.Token+"/content")
		testutil.SetRequestPathValue(contentCtx, "token", openShare.Token)
		HandlePublicShareContent(deps, contentCtx)
		require.Equal(t, http.StatusGone, contentW.Code)
	})
}

func TestShareRevocationConcurrentAccess(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
	bookmark := createPublicShareBookmark(t, deps, "Concurrent Bookmark", "<p>concurrent</p>")

	share, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: bookmark.ID,
		OwnerID:    1,
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				_, _ = deps.Domains().Shares().ResolvePublicShare(ctx, share.Token, "")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = deps.Domains().Shares().RevokeShare(ctx, share.ID)
	}()
	wg.Wait()

	// Every lookup that starts after the revocation transaction committed must
	// observe the revoked state.
	for range 100 {
		_, err := deps.Domains().Shares().ResolvePublicShare(ctx, share.Token, "")
		require.ErrorIs(t, err, model.ErrShareRevoked)
	}
}

func TestConcurrentRevokeOnlyOneTransition(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
	bookmark := createPublicShareBookmark(t, deps, "Race Revoke Bookmark", "<p>race</p>")
	share, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: bookmark.ID,
		OwnerID:    1,
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := deps.Domains().Shares().RevokeShare(ctx, share.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	stored, exists, err := deps.Database().GetShareByID(ctx, share.ID)
	require.NoError(t, err)
	require.True(t, exists)
	require.NotNil(t, stored.RevokedAt)

	_, err = deps.Domains().Shares().ResolvePublicShare(ctx, share.Token, "")
	require.ErrorIs(t, err, model.ErrShareRevoked)
}

func TestPublicShareUnknownToken(t *testing.T) {
	logger := logrus.New()
	_, deps := testutil.GetTestConfigurationAndDependencies(t, context.Background(), logger)

	c, w := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/does-not-exist")
	testutil.SetRequestPathValue(c, "token", "does-not-exist")
	HandlePublicSharePage(deps, c)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.True(t, strings.Contains(w.Body.String(), "不存在"))
}

func TestPublicShareServesArchivedResource(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()
	cfg, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)
	bookmark := createPublicShareBookmark(t, deps, "Archived Share Article", "<p>readable fallback</p>")

	archiveDir := filepath.Join(cfg.Storage.DataDir, "archive")
	require.NoError(t, os.MkdirAll(archiveDir, 0o755))
	archivePath := filepath.Join(archiveDir, strconv.Itoa(bookmark.ID))

	db, err := bbolt.Open(archivePath, 0o644, nil)
	require.NoError(t, err)
	require.NoError(t, db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists([]byte("archive-root"))
		if err != nil {
			return err
		}
		if err := bucket.Put([]byte("type"), []byte("text/html; charset=utf-8")); err != nil {
			return err
		}
		return bucket.Put([]byte("content"), []byte("<html><body>ARCHIVE_SHARE_MARKER</body></html>"))
	}))
	require.NoError(t, db.Close())

	share, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: bookmark.ID,
		OwnerID:    1,
	})
	require.NoError(t, err)

	pageCtx, pageW := testutil.NewTestWebContextWithMethod(http.MethodGet, "/s/"+share.Token)
	testutil.SetRequestPathValue(pageCtx, "token", share.Token)
	HandlePublicSharePage(deps, pageCtx)
	require.Equal(t, http.StatusOK, pageW.Code, pageW.Body.String())
	require.Contains(t, pageW.Body.String(), "/s/"+share.Token+"/archive/file/")

	fileCtx, fileW := testutil.NewTestWebContextWithMethod(http.MethodGet,
		"/s/"+share.Token+"/archive/file/")
	testutil.SetRequestPathValue(fileCtx, "token", share.Token)
	testutil.SetRequestPathValue(fileCtx, "path", "")
	HandlePublicShareArchiveFile(deps, fileCtx)
	require.Equal(t, http.StatusOK, fileW.Code, fileW.Body.String())
	require.Contains(t, fileW.Body.String(), "ARCHIVE_SHARE_MARKER")
	require.Equal(t, "no-store", fileW.Header().Get("Cache-Control"))
}
