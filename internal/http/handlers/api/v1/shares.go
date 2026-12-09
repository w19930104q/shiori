package api_v1

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-shiori/shiori/internal/http/middleware"
	"github.com/go-shiori/shiori/internal/http/response"
	"github.com/go-shiori/shiori/internal/model"
)

type createSharePayload struct {
	Password         string     `json:"password"`
	ExpiresAt        *time.Time `json:"expires_at"`
	ExpiresInSeconds int64      `json:"expires_in_seconds"`
}

func shareAbsoluteURL(r *http.Request, rootPath, token string) string {
	path := model.SharePublicURL(rootPath, token)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return path
	}

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}

	host := r.Host
	if forwardedHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwardedHost != "" {
		host = forwardedHost
	}

	return scheme + "://" + host + path
}

func parseSharePagination(c model.WebContext) (int, int) {
	limit := 100
	offset := 0

	if raw := c.Request().URL.Query().Get("limit"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			if value > 500 {
				value = 500
			}
			limit = value
		}
	}
	if raw := c.Request().URL.Query().Get("offset"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value >= 0 {
			offset = value
		}
	}

	return limit, offset
}

func canManageBookmarkShare(account *model.AccountDTO, bookmark *model.BookmarkDTO) bool {
	if account == nil {
		return false
	}
	if account.IsOwner() {
		return true
	}
	return bookmark != nil && bookmark.OwnerID != nil && *bookmark.OwnerID == account.ID
}

func canManageShare(account *model.AccountDTO, bookmark *model.BookmarkDTO, share *model.ShareDTO) bool {
	if canManageBookmarkShare(account, bookmark) {
		return true
	}
	if account == nil || share == nil {
		return false
	}
	return share.OwnerID != nil && *share.OwnerID == account.ID
}

func sendShareError(c model.WebContext, deps model.Dependencies, err error) {
	var validationErr model.ValidationError
	switch {
	case errors.Is(err, model.ErrShareNotFound), errors.Is(err, model.ErrBookmarkNotFound):
		response.SendError(c, http.StatusNotFound, "Share not found")
	case errors.Is(err, model.ErrShareForbidden):
		response.SendError(c, http.StatusForbidden, "You are not allowed to manage this share")
	case errors.Is(err, model.ErrSharePasswordInvalid):
		response.SendError(c, http.StatusUnauthorized, "Invalid share password")
	case errors.Is(err, model.ErrShareRevoked):
		response.SendError(c, http.StatusGone, "Share has been revoked")
	case errors.Is(err, model.ErrShareExpired):
		response.SendError(c, http.StatusGone, "Share has expired")
	case errors.As(err, &validationErr):
		response.SendError(c, http.StatusBadRequest, validationErr.Message)
	default:
		deps.Logger().WithError(err).Error("share operation failed")
		response.SendInternalServerError(c)
	}
}

func enrichShareURLs(c model.WebContext, deps model.Dependencies, shares []model.ShareDTO) {
	for i := range shares {
		shares[i].URL = shareAbsoluteURL(c.Request(), deps.Config().Http.RootPath, shares[i].Token)
	}
}

// HandleCreateBookmarkShare creates a public share for one bookmark.
//
//	@Summary	Create a public share for a bookmark.
//	@Tags		Bookmark Shares
//	@Security	ApiKeyAuth
//	@Param		id		path	int					true	"Bookmark ID"
//	@Param		payload	body	createSharePayload	true	"Share options"
//	@Produce	json
//	@Success	201		{object}	model.ShareDTO
//	@Failure	400		{object}	nil
//	@Failure	401		{object}	nil
//	@Failure	403		{object}	nil
//	@Failure	404		{object}	nil
//	@Router		/api/v1/bookmarks/{id}/shares [post]
func HandleCreateBookmarkShare(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}
	account := c.GetAccount()

	bookmarkID, err := strconv.Atoi(c.Request().PathValue("id"))
	if err != nil || bookmarkID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid bookmark ID")
		return
	}

	bookmark, err := deps.Domains().Bookmarks().GetBookmark(c.Request().Context(), model.DBID(bookmarkID))
	if err != nil {
		sendShareError(c, deps, err)
		return
	}
	if !canManageBookmarkShare(account, bookmark) {
		response.SendError(c, http.StatusForbidden, "You are not allowed to share this bookmark")
		return
	}

	var payload createSharePayload
	decoder := json.NewDecoder(http.MaxBytesReader(c.ResponseWriter(), c.Request().Body, 1<<16))
	if err := decoder.Decode(&payload); err != nil {
		response.SendError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}
	if payload.ExpiresInSeconds < 0 {
		response.SendError(c, http.StatusBadRequest, "expires_in_seconds must be zero or positive")
		return
	}

	input := model.CreateShareInput{
		BookmarkID: bookmarkID,
		OwnerID:    account.ID,
		Password:   payload.Password,
		ExpiresAt:  payload.ExpiresAt,
	}
	if payload.ExpiresInSeconds > 0 {
		input.ExpiresIn = time.Duration(payload.ExpiresInSeconds) * time.Second
	}

	share, err := deps.Domains().Shares().CreateShare(c.Request().Context(), input)
	if err != nil {
		sendShareError(c, deps, err)
		return
	}

	share.URL = shareAbsoluteURL(c.Request(), deps.Config().Http.RootPath, share.Token)
	share.BookmarkTitle = bookmark.Title
	response.SendJSON(c, http.StatusCreated, share)
}

// HandleListBookmarkShares lists shares for one bookmark.
//
//	@Summary	List shares for a bookmark.
//	@Tags		Bookmark Shares
//	@Security	ApiKeyAuth
//	@Param		id		path	int		true	"Bookmark ID"
//	@Param		limit	query	int		false	"Maximum items (1-500)"
//	@Param		offset	query	int		false	"Offset"
//	@Produce	json
//	@Success	200		{object}	model.PaginatedResponse[model.ShareDTO]
//	@Failure	401		{object}	nil	"Authentication required"
//	@Failure	403		{object}	nil	"Not allowed to manage this bookmark"
//	@Failure	404		{object}	nil	"Bookmark not found"
//	@Router		/api/v1/bookmarks/{id}/shares [get]
func HandleListBookmarkShares(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}
	account := c.GetAccount()

	bookmarkID, err := strconv.Atoi(c.Request().PathValue("id"))
	if err != nil || bookmarkID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid bookmark ID")
		return
	}

	bookmark, err := deps.Domains().Bookmarks().GetBookmark(c.Request().Context(), model.DBID(bookmarkID))
	if err != nil {
		sendShareError(c, deps, err)
		return
	}
	if !canManageBookmarkShare(account, bookmark) {
		response.SendError(c, http.StatusForbidden, "You are not allowed to view shares for this bookmark")
		return
	}

	limit, offset := parseSharePagination(c)
	shares, err := deps.Domains().Shares().ListShares(c.Request().Context(), model.DBListSharesOptions{
		BookmarkID: bookmarkID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		sendShareError(c, deps, err)
		return
	}

	enrichShareURLs(c, deps, shares)
	for i := range shares {
		shares[i].BookmarkTitle = bookmark.Title
	}
	response.SendJSON(c, http.StatusOK, model.PaginatedResponse[model.ShareDTO]{Items: shares, Total: len(shares)})
}

// HandleListShares lists shares visible to the authenticated account.
// Administrators can list every share; other accounts are limited to shares they created.
//
//	@Summary	List shares visible to the current account.
//	@Tags		Bookmark Shares
//	@Security	ApiKeyAuth
//	@Param		bookmark_id	query	int		false	"Filter by bookmark ID"
//	@Param		limit		query	int		false	"Maximum items (1-500)"
//	@Param		offset		query	int		false	"Offset"
//	@Produce	json
//	@Success	200	{object}	model.PaginatedResponse[model.ShareDTO]
//	@Failure	401	{object}	nil	"Authentication required"
//	@Router		/api/v1/shares [get]
func HandleListShares(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}
	account := c.GetAccount()

	limit, offset := parseSharePagination(c)
	opts := model.DBListSharesOptions{Limit: limit, Offset: offset}

	if raw := c.Request().URL.Query().Get("bookmark_id"); raw != "" {
		bookmarkID, err := strconv.Atoi(raw)
		if err != nil || bookmarkID <= 0 {
			response.SendError(c, http.StatusBadRequest, "Invalid bookmark_id")
			return
		}
		opts.BookmarkID = bookmarkID
	}

	if !account.IsOwner() {
		ownerID := account.ID
		opts.OwnerID = &ownerID
	}

	shares, err := deps.Domains().Shares().ListShares(c.Request().Context(), opts)
	if err != nil {
		sendShareError(c, deps, err)
		return
	}

	enrichShareURLs(c, deps, shares)
	response.SendJSON(c, http.StatusOK, model.PaginatedResponse[model.ShareDTO]{Items: shares, Total: len(shares)})
}

func revokeShareRequest(c model.WebContext, deps model.Dependencies, shareID int64, expectedBookmarkID int) {
	account := c.GetAccount()
	share, err := deps.Domains().Shares().GetShare(c.Request().Context(), shareID)
	if err != nil {
		sendShareError(c, deps, err)
		return
	}
	if expectedBookmarkID > 0 && share.BookmarkID != expectedBookmarkID {
		response.SendError(c, http.StatusNotFound, "Share not found")
		return
	}

	bookmark, err := deps.Domains().Bookmarks().GetBookmark(c.Request().Context(), model.DBID(share.BookmarkID))
	if err != nil && !errors.Is(err, model.ErrBookmarkNotFound) {
		sendShareError(c, deps, err)
		return
	}
	if !canManageShare(account, bookmark, share) {
		response.SendError(c, http.StatusForbidden, "You are not allowed to revoke this share")
		return
	}

	revoked, err := deps.Domains().Shares().RevokeShare(c.Request().Context(), shareID)
	if err != nil {
		sendShareError(c, deps, err)
		return
	}
	revoked.URL = shareAbsoluteURL(c.Request(), deps.Config().Http.RootPath, revoked.Token)
	response.SendJSON(c, http.StatusOK, revoked)
}

// HandleRevokeBookmarkShare revokes a share nested under a bookmark.
//
//	@Summary	Revoke a share for a bookmark.
//	@Tags		Bookmark Shares
//	@Security	ApiKeyAuth
//	@Param		id			path	int	true	"Bookmark ID"
//	@Param		shareId		path	int	true	"Share ID"
//	@Produce	json
//	@Success	200	{object}	model.ShareDTO
//	@Failure	401	{object}	nil	"Authentication required"
//	@Failure	403	{object}	nil	"Not allowed to revoke this share"
//	@Failure	404	{object}	nil	"Share not found"
//	@Router		/api/v1/bookmarks/{id}/shares/{shareId} [delete]
func HandleRevokeBookmarkShare(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, err := strconv.Atoi(c.Request().PathValue("id"))
	if err != nil || bookmarkID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid bookmark ID")
		return
	}
	shareID, err := strconv.ParseInt(c.Request().PathValue("shareId"), 10, 64)
	if err != nil || shareID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid share ID")
		return
	}

	revokeShareRequest(c, deps, shareID, bookmarkID)
}

// HandleRevokeShare revokes a share by ID. Administrators may revoke any share.
//
//	@Summary	Revoke a share by ID.
//	@Tags		Bookmark Shares
//	@Security	ApiKeyAuth
//	@Param		id	path	int	true	"Share ID"
//	@Produce	json
//	@Success	200	{object}	model.ShareDTO
//	@Failure	401	{object}	nil	"Authentication required"
//	@Failure	403	{object}	nil	"Not allowed to revoke this share"
//	@Failure	404	{object}	nil	"Share not found"
//	@Router		/api/v1/shares/{id} [delete]
func HandleRevokeShare(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	shareID, err := strconv.ParseInt(c.Request().PathValue("id"), 10, 64)
	if err != nil || shareID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid share ID")
		return
	}

	revokeShareRequest(c, deps, shareID, 0)
}
