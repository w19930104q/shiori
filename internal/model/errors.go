package model

import "errors"

var (
	ErrBookmarkNotFound      = errors.New("bookmark not found")
	ErrBookmarkInvalidID     = errors.New("invalid bookmark ID")
	ErrBookmarkAlreadyExists = errors.New("bookmark already exists")
	ErrTagNotFound           = errors.New("tag not found")
	ErrTagAlreadyExists      = errors.New("tag already exists")

	ErrUnauthorized       = errors.New("unauthorized user")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrNotFound           = errors.New("not found")
	ErrAlreadyExists      = errors.New("already exists")
	ErrPipelineStop       = errors.New("pipeline stop")

	ErrShareNotFound         = errors.New("share not found")
	ErrShareRevoked          = errors.New("share has been revoked")
	ErrShareExpired          = errors.New("share has expired")
	ErrSharePasswordRequired = errors.New("share password is required")
	ErrSharePasswordInvalid  = errors.New("invalid share password")
	ErrShareForbidden        = errors.New("you are not allowed to manage this share")
	ErrShareInvalidInput     = errors.New("invalid share input")
)
