package domains

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/go-shiori/shiori/internal/database"
	"github.com/go-shiori/shiori/internal/model"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	shareTokenBytes       = 32
	shareAccessCookieTTL  = 30 * 24 * time.Hour
	maxSharePasswordBytes = 72
	maxShareTTL           = 3650 * 24 * time.Hour
)

// SharesDomain implements share creation, management and public authorization.
type SharesDomain struct {
	deps model.Dependencies
}

var _ model.ShareDomain = (*SharesDomain)(nil)

type shareAccessClaims struct {
	ShareID int64  `json:"share_id"`
	Token   string `json:"token"`
	jwt.RegisteredClaims
}

// NewSharesDomain creates a new SharesDomain.
func NewSharesDomain(deps model.Dependencies) *SharesDomain {
	return &SharesDomain{deps: deps}
}

func generateShareToken() (string, error) {
	buf := make([]byte, shareTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func normalizeShareExpiry(input model.CreateShareInput) (*string, error) {
	var expiresAt time.Time

	switch {
	case input.ExpiresAt != nil:
		expiresAt = input.ExpiresAt.UTC().Truncate(time.Second)
	case input.ExpiresIn > 0:
		if input.ExpiresIn < time.Second {
			return nil, model.NewValidationError("expires_in", "expiration must be at least one second")
		}
		if input.ExpiresIn > maxShareTTL {
			return nil, model.NewValidationError("expires_in", "expiration must not exceed 10 years")
		}
		expiresAt = time.Now().UTC().Add(input.ExpiresIn).Truncate(time.Second)
	default:
		return nil, nil
	}

	if !expiresAt.After(time.Now().UTC().Add(time.Second)) {
		return nil, model.NewValidationError("expires_at", "expiration must be in the future")
	}
	if expiresAt.After(time.Now().UTC().Add(maxShareTTL)) {
		return nil, model.NewValidationError("expires_at", "expiration must not exceed 10 years")
	}

	value := expiresAt.Format(model.DatabaseDateFormat)
	return &value, nil
}

func (d *SharesDomain) shareURL(token string) string {
	return model.SharePublicURL(d.deps.Config().Http.RootPath, token)
}

// CreateShare creates a new share for a bookmark.
func (d *SharesDomain) CreateShare(ctx context.Context, input model.CreateShareInput) (*model.ShareDTO, error) {
	if input.BookmarkID <= 0 {
		return nil, model.NewValidationError("bookmark_id", "bookmark ID must be positive")
	}
	if len(input.Password) > maxSharePasswordBytes {
		return nil, model.NewValidationError("password", "password must not exceed 72 bytes")
	}

	expiresAt, err := normalizeShareExpiry(input)
	if err != nil {
		return nil, err
	}

	passwordHash := ""
	if input.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, fmt.Errorf("failed to hash share password: %w", err)
		}
		passwordHash = string(hash)
	}

	var ownerID *model.DBID
	if input.OwnerID > 0 {
		id := input.OwnerID
		ownerID = &id
	}

	var created *model.Share
	for attempt := 0; attempt < 3; attempt++ {
		token, err := generateShareToken()
		if err != nil {
			return nil, err
		}

		share := &model.Share{
			Token:        token,
			BookmarkID:   input.BookmarkID,
			OwnerID:      ownerID,
			PasswordHash: passwordHash,
			ExpiresAt:    expiresAt,
		}

		created, err = d.deps.Database().CreateShare(ctx, share)
		if err == nil {
			break
		}
		if !errors.Is(err, database.ErrAlreadyExists) || attempt == 2 {
			return nil, err
		}
	}

	return created.ToShareDTO(d.shareURL(created.Token), ""), nil
}

// ListShares lists shares using the supplied database filters.
func (d *SharesDomain) ListShares(ctx context.Context, opts model.DBListSharesOptions) ([]model.ShareDTO, error) {
	shares, err := d.deps.Database().ListShares(ctx, opts)
	if err != nil {
		return nil, err
	}

	result := make([]model.ShareDTO, 0, len(shares))
	for i := range shares {
		result = append(result, *shares[i].ToShareDTO(d.shareURL(shares[i].Token), ""))
	}
	return result, nil
}

// GetShare returns one share DTO.
func (d *SharesDomain) GetShare(ctx context.Context, id int64) (*model.ShareDTO, error) {
	share, exists, err := d.deps.Database().GetShareByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, model.ErrShareNotFound
	}
	return share.ToShareDTO(d.shareURL(share.Token), ""), nil
}

// RevokeShare atomically revokes a share.
func (d *SharesDomain) RevokeShare(ctx context.Context, id int64) (*model.ShareDTO, error) {
	_, exists, err := d.deps.Database().GetShareByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, model.ErrShareNotFound
	}

	if _, err := d.deps.Database().RevokeShare(ctx, id); err != nil {
		return nil, err
	}

	updated, exists, err := d.deps.Database().GetShareByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, model.ErrShareNotFound
	}
	return updated.ToShareDTO(d.shareURL(updated.Token), ""), nil
}

func (d *SharesDomain) getActiveShare(ctx context.Context, token string) (*model.Share, error) {
	share, exists, err := d.deps.Database().GetShareByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, model.ErrShareNotFound
	}
	if share.RevokedAt != nil {
		return nil, model.ErrShareRevoked
	}
	if !model.ShareIsActive(share, time.Now().UTC()) {
		return nil, model.ErrShareExpired
	}
	return share, nil
}

func (d *SharesDomain) signAccessCookie(share *model.Share) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(shareAccessCookieTTL)
	if shareExpiry := model.ParseDatabaseTime(share.ExpiresAt); shareExpiry != nil && shareExpiry.Before(expiresAt) {
		expiresAt = *shareExpiry
	}

	claims := shareAccessClaims{
		ShareID: share.ID,
		Token:   share.Token,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
			Subject:   fmt.Sprintf("share:%d", share.ID),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(d.deps.Config().Http.SecretKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to sign share access cookie: %w", err)
	}
	return signed, expiresAt, nil
}

func (d *SharesDomain) validAccessCookie(share *model.Share, accessToken string) bool {
	if accessToken == "" {
		return false
	}

	claims := &shareAccessClaims{}
	token, err := jwt.ParseWithClaims(accessToken, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return d.deps.Config().Http.SecretKey, nil
	})
	if err != nil || token == nil || !token.Valid {
		return false
	}
	return claims.ShareID == share.ID && claims.Token == share.Token
}

// ResolvePublicShare authorizes a visitor request and loads the shared bookmark.
func (d *SharesDomain) ResolvePublicShare(ctx context.Context, token, accessToken string) (*model.PublicShare, error) {
	share, err := d.getActiveShare(ctx, token)
	if err != nil {
		return nil, err
	}

	if share.PasswordHash != "" && !d.validAccessCookie(share, accessToken) {
		return &model.PublicShare{Share: share, PasswordRequired: true}, nil
	}

	bookmark, err := d.deps.Domains().Bookmarks().GetBookmark(ctx, model.DBID(share.BookmarkID))
	if err != nil {
		if errors.Is(err, model.ErrBookmarkNotFound) {
			return nil, model.ErrShareNotFound
		}
		return nil, fmt.Errorf("failed to load shared bookmark: %w", err)
	}

	return &model.PublicShare{
		Share:            share,
		Bookmark:         bookmark,
		PasswordRequired: false,
		Unlocked:         true,
	}, nil
}

// UnlockShare verifies the share password and returns a signed access cookie value.
func (d *SharesDomain) UnlockShare(ctx context.Context, token, password string) (string, time.Time, error) {
	share, err := d.getActiveShare(ctx, token)
	if err != nil {
		return "", time.Time{}, err
	}
	if share.PasswordHash == "" {
		return "", time.Time{}, nil
	}

	if err := bcrypt.CompareHashAndPassword([]byte(share.PasswordHash), []byte(password)); err != nil {
		return "", time.Time{}, model.ErrSharePasswordInvalid
	}

	cookieValue, expiresAt, err := d.signAccessCookie(share)
	if err != nil {
		return "", time.Time{}, err
	}
	return cookieValue, expiresAt, nil
}
