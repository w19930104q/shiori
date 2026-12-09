package model

import (
	"context"
	"strings"
	"time"
)

// ShareAccessCookiePrefix is the prefix for the per-share access cookie.
// The full cookie name includes the unguessable share token.
const ShareAccessCookiePrefix = "shiori_share_"

// Share is the database representation of a public bookmark share.
type Share struct {
	ID           int64   `db:"id" json:"id"`
	Token        string  `db:"token" json:"token"`
	BookmarkID   int     `db:"bookmark_id" json:"bookmark_id"`
	OwnerID      *DBID   `db:"owner_id" json:"owner_id,omitempty"`
	PasswordHash string  `db:"password_hash" json:"-"`
	ExpiresAt    *string `db:"expires_at" json:"-"`
	RevokedAt    *string `db:"revoked_at" json:"-"`
	CreatedAt    string  `db:"created_at" json:"created_at"`
	UpdatedAt    string  `db:"updated_at" json:"updated_at"`
}

// ShareDTO is the authenticated representation of a share. Password hashes and
// database time strings are never returned directly.
type ShareDTO struct {
	ID            int64      `json:"ID"`
	Token         string     `json:"Token"`
	BookmarkID    int        `json:"BookmarkID"`
	OwnerID       *DBID      `json:"OwnerID,omitempty"`
	URL           string     `json:"URL"`
	HasPassword   bool       `json:"HasPassword"`
	Active        bool       `json:"Active"`
	ExpiresAt     *time.Time `json:"ExpiresAt,omitempty"`
	RevokedAt     *time.Time `json:"RevokedAt,omitempty"`
	CreatedAt     string     `json:"CreatedAt"`
	UpdatedAt     string     `json:"UpdatedAt"`
	BookmarkTitle string     `json:"BookmarkTitle,omitempty"`
}

// PublicShare is the result of authorizing a visitor request. It contains only
// the shared bookmark data needed to render the public page.
type PublicShare struct {
	Share            *Share
	Bookmark         *BookmarkDTO
	PasswordRequired bool
	Unlocked         bool
}

// CreateShareInput contains the validated values used to create a share.
type CreateShareInput struct {
	BookmarkID int
	OwnerID    DBID
	Password   string
	ExpiresAt  *time.Time
	ExpiresIn  time.Duration
}

// DBListSharesOptions controls authenticated share listing.
type DBListSharesOptions struct {
	BookmarkID int
	OwnerID    *DBID
	ActiveOnly bool
	Limit      int
	Offset     int
}

// ShareDomain contains share creation, management and public access logic.
type ShareDomain interface {
	CreateShare(ctx context.Context, input CreateShareInput) (*ShareDTO, error)
	ListShares(ctx context.Context, opts DBListSharesOptions) ([]ShareDTO, error)
	GetShare(ctx context.Context, id int64) (*ShareDTO, error)
	RevokeShare(ctx context.Context, id int64) (*ShareDTO, error)
	ResolvePublicShare(ctx context.Context, token, accessToken string) (*PublicShare, error)
	UnlockShare(ctx context.Context, token, password string) (string, time.Time, error)
}

// ParseDatabaseTime parses a UTC timestamp stored using DatabaseDateFormat.
func ParseDatabaseTime(value *string) *time.Time {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}

	parsed, err := time.ParseInLocation(DatabaseDateFormat, *value, time.UTC)
	if err != nil {
		return nil
	}
	return &parsed
}

// ShareIsActive reports whether a share is neither revoked nor expired at now.
func ShareIsActive(share *Share, now time.Time) bool {
	if share == nil || share.RevokedAt != nil {
		return false
	}

	if expiresAt := ParseDatabaseTime(share.ExpiresAt); expiresAt != nil {
		return expiresAt.After(now)
	}

	return true
}

// SharePublicURL builds the path portion of the public share URL.
func SharePublicURL(rootPath, token string) string {
	root := rootPath
	if root == "" {
		root = "/"
	}
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return root + "s/" + token
}

// ShareAccessCookieName returns the cookie name for one share token.
func ShareAccessCookieName(token string) string {
	return ShareAccessCookiePrefix + token
}

// ToShareDTO converts a database share to an API DTO.
func (s *Share) ToShareDTO(url string, bookmarkTitle string) *ShareDTO {
	if s == nil {
		return nil
	}

	return &ShareDTO{
		ID:            s.ID,
		Token:         s.Token,
		BookmarkID:    s.BookmarkID,
		OwnerID:       s.OwnerID,
		URL:           url,
		HasPassword:   s.PasswordHash != "",
		Active:        ShareIsActive(s, time.Now().UTC()),
		ExpiresAt:     ParseDatabaseTime(s.ExpiresAt),
		RevokedAt:     ParseDatabaseTime(s.RevokedAt),
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
		BookmarkTitle: bookmarkTitle,
	}
}
