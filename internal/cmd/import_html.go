package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/go-shiori/shiori/internal/core"
	"github.com/go-shiori/shiori/internal/model"
	"golang.org/x/net/html"
)

const defaultImportBatchSize = 200

type htmlImportOptions struct {
	GenerateTags bool
	BatchSize    int
	Progress     func(processed, total, created, merged int)
}

type htmlImportFailure struct {
	URL    string
	Reason string
}

type htmlImportReport struct {
	Total           int
	Created         int
	Merged          int
	DuplicateInFile int
	Failed          int
	Failures        []htmlImportFailure
}

type parsedBookmark struct {
	bookmark model.BookmarkDTO
	url      string
}

type folder struct {
	name  string
	depth int
}

// ImportBookmarksFromHTML imports a browser-exported Netscape bookmark HTML
// file in small, independent transactions. Re-running an interrupted import is
// safe because URLs are checked again before every batch.
func ImportBookmarksFromHTML(ctx context.Context, db model.DB, reader io.ReadSeeker, options htmlImportOptions) (htmlImportReport, error) {
	report := htmlImportReport{Failures: []htmlImportFailure{}}
	if options.BatchSize <= 0 {
		options.BatchSize = defaultImportBatchSize
	}
	if options.BatchSize > defaultImportBatchSize {
		options.BatchSize = defaultImportBatchSize
	}

	total, err := countBookmarkAnchors(reader)
	if err != nil {
		return report, fmt.Errorf("count bookmarks in HTML: %w", err)
	}

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return report, fmt.Errorf("rewind bookmark HTML: %w", err)
	}

	seenURLs := make(map[string]*parsedBookmark)
	processedURLs := make(map[string]struct{})
	batch := make([]parsedBookmark, 0, options.BatchSize)

	emitProgress := func() {
		if options.Progress != nil {
			options.Progress(report.Total, total, report.Created, report.Merged)
		}
	}

	onBookmark := func(bookmark model.BookmarkDTO) error {
		return appendImportedBookmark(ctx, db, bookmark, options.BatchSize, seenURLs, processedURLs, &batch, &report, emitProgress)
	}

	onFailure := func(rawURL, reason string) {
		report.Total++
		report.Failed++
		report.Failures = append(report.Failures, htmlImportFailure{URL: rawURL, Reason: reason})
		emitProgress()
	}

	if err := parseBookmarkHTML(ctx, reader, options.GenerateTags, onBookmark, onFailure); err != nil {
		return report, err
	}

	if len(batch) > 0 {
		if err := saveImportBatch(ctx, db, batch, &report); err != nil {
			return report, err
		}
		emitProgress()
	}

	return report, nil
}

func appendImportedBookmark(
	ctx context.Context,
	db model.DB,
	bookmark model.BookmarkDTO,
	batchSize int,
	seenURLs map[string]*parsedBookmark,
	processedURLs map[string]struct{},
	batch *[]parsedBookmark,
	report *htmlImportReport,
	emitProgress func(),
) error {
	if _, processed := processedURLs[bookmark.URL]; processed {
		report.DuplicateInFile++
		return nil
	}

	if existing, exists := seenURLs[bookmark.URL]; exists {
		report.DuplicateInFile++
		mergeIncomingBookmark(&existing.bookmark, bookmark)
		return nil
	}

	*batch = append(*batch, parsedBookmark{bookmark: bookmark, url: bookmark.URL})
	seenURLs[bookmark.URL] = &(*batch)[len(*batch)-1]
	if len(*batch) < batchSize {
		return nil
	}

	if err := saveImportBatch(ctx, db, *batch, report); err != nil {
		return err
	}

	for _, item := range *batch {
		processedURLs[item.url] = struct{}{}
	}
	*batch = (*batch)[:0]
	clear(seenURLs)
	emitProgress()
	return nil
}

func countBookmarkAnchors(reader io.ReadSeeker) (int, error) {
	tokenizer := html.NewTokenizer(bufio.NewReader(reader))
	count := 0

	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			if tokenizer.Err() == io.EOF {
				return count, nil
			}
			return 0, tokenizer.Err()
		case html.StartTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "a" {
				count++
			}
		case html.SelfClosingTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "a" {
				count++
			}
		}
	}
}

func parseBookmarkHTML(
	ctx context.Context,
	reader io.Reader,
	generateTags bool,
	onBookmark func(model.BookmarkDTO) error,
	onFailure func(rawURL, reason string),
) error {
	tokenizer := html.NewTokenizer(bufio.NewReader(reader))
	folders := []folder{{}}
	var lastHeading string
	var currentText strings.Builder
	var currentAnchor model.BookmarkDTO
	var rawAnchorURL string
	var anchorDateAttr string
	inAnchor := false
	inHeading := false
	headingDepth := 0
	dlDepth := 0

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		switch tokenizer.Next() {
		case html.ErrorToken:
			if tokenizer.Err() == io.EOF {
				return nil
			}
			return tokenizer.Err()
		case html.TextToken:
			if inAnchor || inHeading {
				currentText.Write(tokenizer.Text())
			}
		case html.StartTagToken:
			token := tokenizer.Token()
			tagName := token.Data
			isSelfClosing := token.Type == html.SelfClosingTagToken

			switch tagName {
			case "h3":
				if inHeading {
					break
				}
				inHeading = true
				headingDepth++
				currentText.Reset()
				if isSelfClosing {
					lastHeading = ""
					inHeading = false
					headingDepth--
				}
			case "dl":
				dlDepth++
				folders = append(folders, folder{name: lastHeading, depth: dlDepth})
				lastHeading = ""
			case "a":
				rawURL, attrTags, dateAttr := anchorAttributes(token)
				inAnchor = true
				currentText.Reset()
				rawAnchorURL = rawURL
				anchorDateAttr = dateAttr
				currentAnchor = model.BookmarkDTO{Tags: parseImportTags(attrTags)}
				if generateTags && normalizeSpace(folders[len(folders)-1].name) != "" {
					currentAnchor.Tags = append(currentAnchor.Tags, model.TagDTO{
						Tag: model.Tag{Name: normalizeSpace(folders[len(folders)-1].name)},
					})
				}
				if isSelfClosing {
					if err := finishAnchor(currentText.String(), rawAnchorURL, anchorDateAttr, currentAnchor, onBookmark, onFailure); err != nil {
						return err
					}
					inAnchor = false
				}
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			switch string(name) {
			case "dl":
				if len(folders) > 1 && folders[len(folders)-1].depth == dlDepth {
					folders = folders[:len(folders)-1]
				}
				if dlDepth > 0 {
					dlDepth--
				}
			case "h3":
				if headingDepth == 0 {
					break
				}
				headingDepth--
				if headingDepth > 0 || !inHeading {
					break
				}
				lastHeading = normalizeSpace(html.UnescapeString(currentText.String()))
				inHeading = false
			case "a":
				if err := finishAnchor(currentText.String(), rawAnchorURL, anchorDateAttr, currentAnchor, onBookmark, onFailure); err != nil {
					return err
				}
				inAnchor = false
			}
		}
	}
}

func finishAnchor(
	text string,
	rawURL string,
	dateAttr string,
	anchor model.BookmarkDTO,
	onBookmark func(model.BookmarkDTO) error,
	onFailure func(rawURL, reason string),
) error {
	bookmark, err := buildImportedBookmark(rawURL, html.UnescapeString(text), "", dateAttr)
	if err != nil {
		onFailure(rawURL, err.Error())
		return nil
	}
	bookmark.Tags = anchor.Tags
	if err := onBookmark(bookmark); err != nil {
		return err
	}
	return nil
}

func anchorAttributes(token html.Token) (url, tags, dateAttr string) {
	for _, attr := range token.Attr {
		switch strings.ToLower(attr.Key) {
		case "href":
			url = attr.Val
		case "tags":
			tags = attr.Val
		case "last_modified":
			dateAttr = attr.Val
		case "add_date":
			if dateAttr == "" {
				dateAttr = attr.Val
			}
		}
	}
	return url, tags, dateAttr
}

func buildImportedBookmark(rawURL, title, rawTags, dateAttr string) (model.BookmarkDTO, error) {
	cleanURL, err := core.RemoveUTMParams(rawURL)
	if err != nil {
		return model.BookmarkDTO{}, fmt.Errorf("invalid URL: %w", err)
	}

	modifiedDate := time.Now()
	if dateAttr != "" {
		modifiedTimestamp, err := strconv.ParseInt(dateAttr, 10, 64)
		if err != nil {
			return model.BookmarkDTO{}, fmt.Errorf("invalid bookmark date: %w", err)
		}
		modifiedDate = time.Unix(modifiedTimestamp, 0)
	}

	modifiedAt := modifiedDate.Format(model.DatabaseDateFormat)
	tags := parseImportTags(rawTags)

	return model.BookmarkDTO{
		Bookmark: model.Bookmark{
			URL:        cleanURL,
			Title:      validateTitle(title, cleanURL),
			ModifiedAt: modifiedAt,
		},
		Tags: tags,
	}, nil
}

func parseImportTags(rawTags string) []model.TagDTO {
	seen := make(map[string]struct{})
	tags := []model.TagDTO{}

	for _, rawTag := range strings.Split(rawTags, ",") {
		name := normalizeImportTagName(rawTag)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}

		seen[name] = struct{}{}
		tags = append(tags, model.TagDTO{Tag: model.Tag{Name: name}})
	}

	return tags
}

func saveImportBatch(ctx context.Context, db model.DB, batch []parsedBookmark, report *htmlImportReport) error {
	urls := make([]string, 0, len(batch))
	for _, item := range batch {
		urls = append(urls, item.url)
	}

	existingByURL, err := db.GetBookmarksByURLs(ctx, urls)
	if err != nil {
		return err
	}

	creates := make([]model.BookmarkDTO, 0, len(batch))
	updates := make([]model.BookmarkDTO, 0, len(batch))
	updateURLs := make(map[string]struct{}, len(batch))
	failures := make(map[string]string)

	for _, item := range batch {
		report.Total++
		existing, exists := existingByURL[item.url]
		if !exists {
			creates = append(creates, item.bookmark)
			report.Created++
			continue
		}

		mergedBookmark := mergeBookmarkForImport(existing, item.bookmark)
		updateURLs[item.url] = struct{}{}
		updates = append(updates, mergedBookmark)
		report.Merged++
	}

	if len(creates) > 0 {
		if _, err := db.SaveBookmarks(ctx, true, creates...); err != nil {
			saveImportBatchOneByOne(ctx, db, creates, true, failures)
		}
	}

	if len(updates) > 0 {
		if _, err := db.SaveBookmarks(ctx, false, updates...); err != nil {
			saveImportBatchOneByOne(ctx, db, updates, false, failures)
		}
	}

	for _, item := range batch {
		if reason, failed := failures[item.url]; failed {
			report.Failed++
			report.Failures = append(report.Failures, htmlImportFailure{URL: item.url, Reason: reason})
			if _, existing := updateURLs[item.url]; !existing {
				report.Created--
			} else {
				report.Merged--
			}
		}
	}

	return nil
}

func saveImportBatchOneByOne(
	ctx context.Context,
	db model.DB,
	bookmarks []model.BookmarkDTO,
	create bool,
	failures map[string]string,
) {
	for _, bookmark := range bookmarks {
		if _, err := db.SaveBookmarks(ctx, create, bookmark); err != nil {
			failures[bookmark.URL] = err.Error()
		}
	}
}

func mergeBookmarkForImport(existing, incoming model.BookmarkDTO) model.BookmarkDTO {
	merged := existing
	if len([]rune(incoming.Title)) > len([]rune(existing.Title)) {
		merged.Title = incoming.Title
	}
	merged.Tags = mergeTagDTOs(existing.Tags, incoming.Tags)
	return merged
}

func mergeIncomingBookmark(target *model.BookmarkDTO, incoming model.BookmarkDTO) {
	if len([]rune(incoming.Title)) > len([]rune(target.Title)) {
		target.Title = incoming.Title
	}
	target.Tags = mergeTagDTOs(target.Tags, incoming.Tags)
}

func mergeTagDTOs(existing, incoming []model.TagDTO) []model.TagDTO {
	merged := make([]model.TagDTO, 0, len(existing)+len(incoming))
	seen := make(map[string]struct{})

	for _, tag := range existing {
		name := normalizeImportTagName(tag.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		merged = append(merged, tag)
	}

	for _, tag := range incoming {
		name := normalizeImportTagName(tag.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		merged = append(merged, model.TagDTO{Tag: model.Tag{Name: name}})
	}

	return merged
}

func normalizeImportTagName(name string) string {
	return strings.ToLower(normalizeSpace(name))
}
