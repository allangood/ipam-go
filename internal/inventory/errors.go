package inventory

import (
	"errors"
	"fmt"
	"strings"
)

var ErrNotFound = errors.New("not found")

// ValidationError: the request is wrong; nothing was changed.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

// ConflictError: the data changed outside the app since the user loaded it.
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// ConfirmError: the request is allowed but has warnings; resend with confirm=true.
type ConfirmError struct{ Warnings []string }

func (e *ConfirmError) Error() string {
	return "confirmation required: " + strings.Join(e.Warnings, "; ")
}

// StepError: one step of a change failed. Step names it for the user.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return e.Step + " failed: " + e.Err.Error() }
func (e *StepError) Unwrap() error { return e.Err }

// UnavailableError: Kea, AdGuard or the scanner could not be used.
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

func unavailable(service string, err error) error {
	return &UnavailableError{Msg: fmt.Sprintf("%s request failed: %v", service, err)}
}
