package model

const (
	HighlightStatusActive  = "active"
	HighlightStatusInvalid = "invalid"
)

// HighlightAnchor stores text-based location information that remains usable
// after an archived document is fetched again. It deliberately does not depend
// on element ids or DOM node indexes.
type HighlightAnchor struct {
	Text          string `json:"text" db:"anchor_text"`
	Prefix        string `json:"prefix" db:"prefix"`
	Suffix        string `json:"suffix" db:"suffix"`
	ParagraphText string `json:"paragraphText" db:"paragraph_text"`
	ParagraphHash string `json:"paragraphHash" db:"paragraph_hash"`
	StartOffset   int    `json:"startOffset" db:"start_offset"`
	EndOffset     int    `json:"endOffset" db:"end_offset"`
	LocationLabel string `json:"locationLabel" db:"location_label"`
}

// Highlight is a persisted text selection on an archived bookmark.
type Highlight struct {
	ID         int             `json:"id" db:"id"`
	BookmarkID int             `json:"bookmarkId" db:"bookmark_id"`
	Text       string          `json:"text" db:"text"`
	Anchor     HighlightAnchor `json:"anchor" db:"-"`
	AnchorHash string          `json:"anchorHash" db:"anchor_hash"`
	Status     string          `json:"status" db:"status"`
	CreatedAt  string          `json:"createdAt" db:"created_at"`
}

// HighlightStatusItem identifies one highlight whose validity was determined
// by trying to resolve it against the current archived document.
type HighlightStatusItem struct {
	ID     int    `json:"id"`
	Status string `json:"status"`
}

func ValidHighlightStatus(status string) bool {
	return status == HighlightStatusActive || status == HighlightStatusInvalid
}
