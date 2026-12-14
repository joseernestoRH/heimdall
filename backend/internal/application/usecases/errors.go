package usecases

import "errors"

var (
	// ErrForbidden is returned when the caller is not allowed to access a monitor.
	ErrForbidden = errors.New("forbidden")
	// ErrInvalidVersion is returned when an optimistic-lock version is missing or invalid.
	ErrInvalidVersion = errors.New("invalid version")
)
