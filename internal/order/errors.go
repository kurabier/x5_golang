package order

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound                = errors.New("order not found")
	ErrInvalidStatusTransition = errors.New("status transition is not allowed")
	ErrValidation              = errors.New("validation failed")
	ErrAlreadyExists           = errors.New("order already exists")
)

type ValidationError struct {
	Field   string
	Message string
}

func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error { return ErrValidation }
