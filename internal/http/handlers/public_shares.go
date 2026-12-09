package handlers

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-shiori/shiori/internal/http/response"
	"github.com/go-shiori/shiori/internal/model"
)

//go:embed share_page.html
var sharePageFS embed.FS

var sharePageTemplate = template.Must(template.ParseFS(sharePageFS, "share_page.html"))

type sharePageData struct {
	State       string
	Token       string
	Title       string
	OriginalURL string
	HasArchive  bool
	HasReadable bool
	ArchiveURL  string
	ContentURL  string
	UnlockURL   string
}

func shareBasePath(deps model.Dependencies, token string) string {
	root := strings.TrimSuffix(deps.Config().Http.RootPath, "/")
	return root + "/s/" + token
}

func renderSharePage(deps model.Dependencies, c model.WebContext, status int, data sharePageData) {
	headers := c.ResponseWriter().Header()
	headers.Set("Content-Type", "text/html; charset=utf-8")
	headers.Set("Cache-Control", "no-store")
	headers.Set("X-Robots-Tag", "noindex, nofollow")
	c.ResponseWriter().WriteHeader(status)

	if err := sharePageTemplate.Execute(c.ResponseWriter(), data); err != nil {
		deps.Logger().WithError(err).WithField("share_token", data.Token).Error("failed to render public share page")
	}
}

func shareErrorStatus(err error) int {
	switch {
	case errors.Is(err, model.ErrShareRevoked), errors.Is(err, model.ErrShareExpired):
		return http.StatusGone
	case errors.Is(err, model.ErrShareNotFound):
		return http.StatusNotFound
	case errors.Is(err, model.ErrSharePasswordInvalid):
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

func shareErrorMessage(err error) string {
	switch {
	case errors.Is(err, model.ErrShareRevoked):
		return "分享链接已被撤销"
	case errors.Is(err, model.ErrShareExpired):
		return "分享链接已过期"
	case errors.Is(err, model.ErrShareNotFound):
		return "分享链接不存在"
	case errors.Is(err, model.ErrSharePasswordInvalid):
		return "访问密码错误"
	default:
		return "服务器处理分享请求时出错"
	}
}

func renderShareAccessError(deps model.Dependencies, c model.WebContext, err error) {
	switch {
	case errors.Is(err, model.ErrShareRevoked):
		renderSharePage(deps, c, http.StatusGone, sharePageData{State: "revoked"})
	case errors.Is(err, model.ErrShareExpired):
		renderSharePage(deps, c, http.StatusGone, sharePageData{State: "expired"})
	case errors.Is(err, model.ErrShareNotFound):
		renderSharePage(deps, c, http.StatusNotFound, sharePageData{State: "not-found"})
	default:
		renderSharePage(deps, c, http.StatusInternalServerError, sharePageData{State: "error"})
	}
}

func resolvePublicShare(c model.WebContext, deps model.Dependencies, token string) (*model.PublicShare, bool) {
	accessToken := ""
	if cookie, err := c.Request().Cookie(model.ShareAccessCookieName(token)); err == nil {
		accessToken = cookie.Value
	}

	access, err := deps.Domains().Shares().ResolvePublicShare(c.Request().Context(), token, accessToken)
	if err != nil {
		deps.Logger().WithError(err).WithField("share_token", token).Warn("public share access denied")
		renderShareAccessError(deps, c, err)
		return nil, false
	}
	return access, true
}

func shareRequestIsSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// HandlePublicSharePage renders the visitor-facing share page.
func HandlePublicSharePage(deps model.Dependencies, c model.WebContext) {
	token := c.Request().PathValue("token")
	access, ok := resolvePublicShare(c, deps, token)
	if !ok {
		return
	}

	basePath := shareBasePath(deps, token)
	if access.PasswordRequired {
		renderSharePage(deps, c, http.StatusUnauthorized, sharePageData{
			State:     "locked",
			Token:     token,
			UnlockURL: basePath + "/unlock",
		})
		return
	}

	bookmark := access.Bookmark
	hasArchive := deps.Domains().Bookmarks().HasArchive(bookmark)
	hasReadable := strings.TrimSpace(bookmark.HTML) != "" || strings.TrimSpace(bookmark.Content) != ""

	state := "active"
	if !hasArchive && !hasReadable {
		state = "unavailable"
	}

	renderSharePage(deps, c, http.StatusOK, sharePageData{
		State:       state,
		Token:       token,
		Title:       bookmark.Title,
		OriginalURL: bookmark.URL,
		HasArchive:  hasArchive,
		HasReadable: hasReadable,
		ArchiveURL:  basePath + "/archive/file/",
		ContentURL:  basePath + "/content",
		UnlockURL:   basePath + "/unlock",
	})
}

// HandlePublicShareUnlock verifies a share password and sets the access cookie.
func HandlePublicShareUnlock(deps model.Dependencies, c model.WebContext) {
	token := c.Request().PathValue("token")
	password := ""

	if strings.Contains(c.Request().Header.Get("Content-Type"), "application/json") {
		var payload struct {
			Password string `json:"password"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(c.ResponseWriter(), c.Request().Body, 1<<16))
		if err := decoder.Decode(&payload); err != nil {
			response.SendError(c, http.StatusBadRequest, "Invalid request payload")
			return
		}
		password = payload.Password
	} else {
		if err := c.Request().ParseForm(); err != nil {
			response.SendError(c, http.StatusBadRequest, "Invalid request form")
			return
		}
		password = c.Request().FormValue("password")
	}

	cookieValue, expiresAt, err := deps.Domains().Shares().UnlockShare(c.Request().Context(), token, password)
	if err != nil {
		response.SendError(c, shareErrorStatus(err), shareErrorMessage(err))
		return
	}

	if cookieValue != "" {
		maxAge := int(time.Until(expiresAt).Seconds())
		if maxAge < 0 {
			maxAge = 0
		}
		http.SetCookie(c.ResponseWriter(), &http.Cookie{
			Name:     model.ShareAccessCookieName(token),
			Value:    cookieValue,
			Path:     "/",
			MaxAge:   maxAge,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   shareRequestIsSecure(c.Request()),
		})
	}

	response.SendJSON(c, http.StatusOK, map[string]bool{"ok": true})
}

// HandlePublicShareContent serves the readable archived HTML for an authorized share.
func HandlePublicShareContent(deps model.Dependencies, c model.WebContext) {
	token := c.Request().PathValue("token")
	access, ok := resolvePublicShare(c, deps, token)
	if !ok {
		return
	}
	if access.PasswordRequired {
		renderSharePage(deps, c, http.StatusUnauthorized, sharePageData{
			State:     "locked",
			Token:     token,
			UnlockURL: shareBasePath(deps, token) + "/unlock",
		})
		return
	}

	bookmark := access.Bookmark
	headers := c.ResponseWriter().Header()
	headers.Set("Cache-Control", "no-store")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "no-referrer")

	if strings.TrimSpace(bookmark.HTML) != "" {
		headers.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(c.ResponseWriter(), bookmark.HTML)
		return
	}

	headers.Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(c.ResponseWriter(), bookmark.Content)
}

// HandlePublicShareArchiveFile serves WARC resources for an authorized share.
func HandlePublicShareArchiveFile(deps model.Dependencies, c model.WebContext) {
	token := c.Request().PathValue("token")
	access, ok := resolvePublicShare(c, deps, token)
	if !ok {
		return
	}
	if access.PasswordRequired {
		response.SendError(c, http.StatusUnauthorized, "Share password is required")
		return
	}

	ServeBookmarkArchiveFile(deps, c, access.Bookmark, c.Request().PathValue("path"), false)
}
