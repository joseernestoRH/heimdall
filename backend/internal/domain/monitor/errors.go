package monitor

import "fmt"

// ErrValidation is the sentinel wrapped by validation failures.
var ErrValidation = errValidation{}

type errValidation struct{}

func (errValidation) Error() string {
	return "monitor validation failed"
}

// ValidationError describes a single invalid monitor field.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Reason)
}

func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

func invalid(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason}
}
