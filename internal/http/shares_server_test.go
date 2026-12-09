package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-shiori/shiori/internal/model"
	"github.com/go-shiori/shiori/internal/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestShareRoutesRegisteredAndPublicLifecycle(t *testing.T) {
	logger := logrus.New()
	ctx := context.Background()
	cfg, deps := testutil.GetTestConfigurationAndDependencies(t, ctx, logger)

	server := NewHttpServer(logger)
	s, err := server.Setup(cfg, deps)
	require.NoError(t, err)

	bookmark := testutil.GetValidBookmark()
	bookmark.Title = "Route Share Article"
	bookmark.HTML = "<p>route-share-marker</p>"
	saved, err := deps.Database().SaveBookmarks(ctx, true, *bookmark)
	require.NoError(t, err)

	share, err := deps.Domains().Shares().CreateShare(ctx, model.CreateShareInput{
		BookmarkID: saved[0].ID,
		OwnerID:    1,
	})
	require.NoError(t, err)

	t.Run("management route requires authentication", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/shares", nil)
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, req)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("public route serves share page", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/s/"+share.Token, nil)
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), bookmark.Title)
		require.Contains(t, w.Body.String(), "/s/"+share.Token+"/content")

		aliasReq := httptest.NewRequest(http.MethodGet, "/share/"+share.Token, nil)
		aliasW := httptest.NewRecorder()
		s.mux.ServeHTTP(aliasW, aliasReq)
		require.Equal(t, http.StatusOK, aliasW.Code, aliasW.Body.String())
		require.Contains(t, aliasW.Body.String(), bookmark.Title)
	})

	t.Run("revocation through domain makes routed request fail", func(t *testing.T) {
		_, err := deps.Domains().Shares().RevokeShare(ctx, share.ID)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/s/"+share.Token, nil)
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, req)
		require.Equal(t, http.StatusGone, w.Code)
		require.Contains(t, w.Body.String(), "已失效")
	})
}
