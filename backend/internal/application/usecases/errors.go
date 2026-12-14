package usecases

import "errors"

var (
	// ErrInvalidVersion is returned when an optimistic-lock version is missing or invalid.
	ErrInvalidVersion = errors.New("invalid version")
)
