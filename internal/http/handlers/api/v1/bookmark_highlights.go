package api_v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-shiori/shiori/internal/http/middleware"
	"github.com/go-shiori/shiori/internal/http/response"
	"github.com/go-shiori/shiori/internal/model"
)

type createHighlightPayload struct {
	Text   string                `json:"text"`
	Anchor model.HighlightAnchor `json:"anchor"`
}

type updateHighlightStatusesPayload struct {
	Highlights []model.HighlightStatusItem `json:"highlights"`
}

func bookmarkIDFromPath(c model.WebContext) (int, bool) {
	bookmarkID, err := strconv.Atoi(c.Request().PathValue("id"))
	if err != nil || bookmarkID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid bookmark ID")
		return 0, false
	}
	return bookmarkID, true
}

// HandleListBookmarkHighlights lists persisted highlights for a bookmark.
//
//	@Summary		List bookmark highlights.
//	@Tags			Bookmarks
//	@Security		ApiKeyAuth
//	@Param			id	path		int	true	"Bookmark ID"
//	@Produce		json
//	@Success		200	{array}		model.Highlight
//	@Failure		400	{object}	nil
//	@Failure		401	{object}	nil
//	@Router			/api/v1/bookmarks/{id}/highlights [get]
func HandleListBookmarkHighlights(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, ok := bookmarkIDFromPath(c)
	if !ok {
		return
	}

	highlights, err := deps.Domains().Bookmarks().GetHighlights(c.Request().Context(), bookmarkID)
	if err != nil {
		deps.Logger().WithError(err).Error("failed to list highlights")
		response.SendInternalServerError(c)
		return
	}

	response.SendJSON(c, http.StatusOK, highlights)
}

// HandleCreateBookmarkHighlight creates an idempotent text highlight.
//
//	@Summary		Create bookmark highlight.
//	@Tags			Bookmarks
//	@Security		ApiKeyAuth
//	@Param			id		path		int						true	"Bookmark ID"
//	@Param			payload	body		createHighlightPayload	true	"Highlight payload"
//	@Produce		json
//	@Success		201	{object}	model.Highlight
//	@Failure		400	{object}	nil
//	@Failure		401	{object}	nil
//	@Failure		404	{object}	nil
//	@Router			/api/v1/bookmarks/{id}/highlights [post]
func HandleCreateBookmarkHighlight(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, ok := bookmarkIDFromPath(c)
	if !ok {
		return
	}

	var payload createHighlightPayload
	if err := json.NewDecoder(c.Request().Body).Decode(&payload); err != nil {
		response.SendError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}

	highlight := model.Highlight{
		BookmarkID: bookmarkID,
		Text:       payload.Text,
		Anchor:     payload.Anchor,
	}
	saved, err := deps.Domains().Bookmarks().CreateHighlight(c.Request().Context(), highlight)
	if err != nil {
		if errors.Is(err, model.ErrInvalidHighlight) {
			response.SendError(c, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, model.ErrBookmarkInvalidID) {
			response.SendError(c, http.StatusBadRequest, "Invalid bookmark ID")
			return
		}
		if errors.Is(err, model.ErrBookmarkNotFound) {
			response.SendError(c, http.StatusNotFound, "Bookmark not found")
			return
		}
		deps.Logger().WithError(err).Error("failed to create highlight")
		response.SendInternalServerError(c)
		return
	}

	response.SendJSON(c, http.StatusCreated, saved)
}

// HandleUpdateBookmarkHighlightStatuses stores validity determined by the client.
//
//	@Summary		Update bookmark highlight statuses.
//	@Tags			Bookmarks
//	@Security		ApiKeyAuth
//	@Param			id		path		int								true	"Bookmark ID"
//	@Param			payload	body		updateHighlightStatusesPayload	true	"Highlight statuses"
//	@Produce		json
//	@Success		200	{object}	map[string]bool
//	@Failure		400	{object}	nil
//	@Failure		401	{object}	nil
//	@Failure		404	{object}	nil
//	@Router			/api/v1/bookmarks/{id}/highlights/status [patch]
func HandleUpdateBookmarkHighlightStatuses(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, ok := bookmarkIDFromPath(c)
	if !ok {
		return
	}

	var payload updateHighlightStatusesPayload
	if err := json.NewDecoder(c.Request().Body).Decode(&payload); err != nil {
		response.SendError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}

	err := deps.Domains().Bookmarks().UpdateHighlightStatuses(
		c.Request().Context(), bookmarkID, payload.Highlights...)
	if err != nil {
		if errors.Is(err, model.ErrInvalidHighlightStatus) {
			response.SendError(c, http.StatusBadRequest, "Invalid highlight status")
			return
		}
		if errors.Is(err, model.ErrNotFound) {
			response.SendError(c, http.StatusNotFound, "Highlight not found")
			return
		}
		deps.Logger().WithError(err).Error("failed to update highlight statuses")
		response.SendInternalServerError(c)
		return
	}

	response.SendJSON(c, http.StatusOK, map[string]bool{"ok": true})
}

// HandleDeleteBookmarkHighlight deletes one highlight.
//
//	@Summary		Delete bookmark highlight.
//	@Tags			Bookmarks
//	@Security		ApiKeyAuth
//	@Param			id			path	int	true	"Bookmark ID"
//	@Param			highlightId	path	int	true	"Highlight ID"
//	@Produce		json
//	@Success		200	{object}	map[string]bool
//	@Failure		400	{object}	nil
//	@Failure		401	{object}	nil
//	@Failure		404	{object}	nil
//	@Router			/api/v1/bookmarks/{id}/highlights/{highlightId} [delete]
func HandleDeleteBookmarkHighlight(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, ok := bookmarkIDFromPath(c)
	if !ok {
		return
	}

	highlightID, err := strconv.Atoi(c.Request().PathValue("highlightId"))
	if err != nil || highlightID <= 0 {
		response.SendError(c, http.StatusBadRequest, "Invalid highlight ID")
		return
	}

	if err := deps.Domains().Bookmarks().DeleteHighlight(
		c.Request().Context(), bookmarkID, highlightID); err != nil {
		if errors.Is(err, model.ErrBookmarkInvalidID) {
			response.SendError(c, http.StatusBadRequest, "Invalid highlight ID")
			return
		}
		if errors.Is(err, model.ErrNotFound) {
			response.SendError(c, http.StatusNotFound, "Highlight not found")
			return
		}
		deps.Logger().WithError(err).Error("failed to delete highlight")
		response.SendInternalServerError(c)
		return
	}

	response.SendJSON(c, http.StatusOK, map[string]bool{"ok": true})
}

// HandleExportBookmarkHighlights exports highlights as plain text.
//
//	@Summary		Export bookmark highlights as text.
//	@Tags			Bookmarks
//	@Security		ApiKeyAuth
//	@Param			id	path		int	true	"Bookmark ID"
//	@Produce		text/plain
//	@Success		200	{string}	string
//	@Failure		401	{object}	nil
//	@Failure		404	{object}	nil
//	@Router			/api/v1/bookmarks/{id}/highlights/export [get]
func HandleExportBookmarkHighlights(deps model.Dependencies, c model.WebContext) {
	if err := middleware.RequireLoggedInUser(deps, c); err != nil {
		return
	}

	bookmarkID, ok := bookmarkIDFromPath(c)
	if !ok {
		return
	}

	highlights, err := deps.Domains().Bookmarks().GetHighlights(c.Request().Context(), bookmarkID)
	if err != nil {
		deps.Logger().WithError(err).Error("failed to export highlights")
		response.SendInternalServerError(c)
		return
	}

	bookmark, err := deps.Domains().Bookmarks().GetBookmark(c.Request().Context(), model.DBID(bookmarkID))
	if err != nil {
		if errors.Is(err, model.ErrBookmarkNotFound) {
			response.SendError(c, http.StatusNotFound, "Bookmark not found")
			return
		}
		response.SendInternalServerError(c)
		return
	}

	text := buildHighlightExportText(bookmark, highlights)
	c.ResponseWriter().Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.ResponseWriter().Header().Set("Content-Disposition",
		`attachment; filename="bookmark-`+strconv.Itoa(bookmarkID)+`-highlights.txt"`)
	c.ResponseWriter().WriteHeader(http.StatusOK)
	_, _ = c.ResponseWriter().Write([]byte(text))
}

func buildHighlightExportText(bookmark *model.BookmarkDTO, highlights []model.Highlight) string {
	var builder []byte
	builder = append(builder, "Bookmark: "...)
	builder = append(builder, bookmark.Title...)
	builder = append(builder, "\nURL: "...)
	builder = append(builder, bookmark.URL...)
	builder = append(builder, "\nHighlights: "...)
	builder = strconv.AppendInt(builder, int64(len(highlights)), 10)
	builder = append(builder, "\n\n"...)

	for index, highlight := range highlights {
		location := highlight.Anchor.LocationLabel
		if location == "" {
			location = "Unknown location"
		}
		builder = strconv.AppendInt(builder, int64(index+1), 10)
		builder = append(builder, ". ["...)
		builder = append(builder, highlight.Status...)
		builder = append(builder, "] "...)
		builder = append(builder, location...)
		builder = append(builder, "\n"...)
		builder = append(builder, "Paragraph: "...)
		builder = append(builder, highlight.Anchor.ParagraphText...)
		builder = append(builder, "\n"...)
		builder = append(builder, highlight.Text...)
		builder = append(builder, fmt.Sprintf("\nCreated: %s\n\n", highlight.CreatedAt)...)
	}

	return string(builder)
}
