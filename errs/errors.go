// Package errs defines Foundry's sentinel errors and structured validation
// errors. Callers test sentinels with errors.Is, which keeps error handling
// stable across the layers of the framework.
package errs

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Sentinel errors returned by Foundry packages. Wrap them with %w to add
// context while keeping errors.Is working.
var (
	// ErrDoesNotExist reports that a query matched no rows.
	ErrDoesNotExist = errors.New("foundry: object does not exist")

	// ErrMultipleObjects reports that a query expected a single row and
	// matched more than one.
	ErrMultipleObjects = errors.New("foundry: multiple objects returned")

	// ErrImproperlyConfigured reports missing or invalid project configuration.
	ErrImproperlyConfigured = errors.New("foundry: improperly configured")

	// ErrSuspiciousOperation reports a request that failed a security check.
	ErrSuspiciousOperation = errors.New("foundry: suspicious operation")

	// ErrPermissionDenied reports that the current user is not allowed to
	// perform the requested operation.
	ErrPermissionDenied = errors.New("foundry: permission denied")

	// ErrValidationFailed is matched by every *ValidationError.
	ErrValidationFailed = errors.New("foundry: validation failed")

	// ErrIntegrity reports a database constraint violation.
	ErrIntegrity = errors.New("foundry: integrity error")

	// ErrNotSupported reports an operation that the active backend cannot
	// perform.
	ErrNotSupported = errors.New("foundry: operation not supported")

	// ErrOverloaded reports temporary capacity exhaustion (for example a full
	// database pool or request queue). HTTP handlers map it to 503.
	ErrOverloaded = errors.New("foundry: service overloaded")
)

// ImproperlyConfigured returns an error that wraps ErrImproperlyConfigured
// with a formatted explanation.
func ImproperlyConfigured(format string, args ...any) error {
	message := strings.TrimPrefix(fmt.Sprintf(format, args...), "foundry: ")
	return fmt.Errorf("%w: %s", ErrImproperlyConfigured, message)
}

// ValidationError collects validation failures, optionally grouped by field.
// The zero value is ready to use.
//
// A ValidationError matches ErrValidationFailed with errors.Is:
//
//	if errors.Is(err, foundry.ErrValidationFailed) {
//		// handle form errors
//	}
type ValidationError struct {
	messages []string
	fields   map[string][]string
}

// NewValidationError returns a ValidationError with one non-field message.
func NewValidationError(format string, args ...any) *ValidationError {
	e := &ValidationError{}
	e.Add("", format, args...)
	return e
}

// NewFieldError returns a ValidationError attached to a single field.
func NewFieldError(field, format string, args ...any) *ValidationError {
	e := &ValidationError{}
	e.Add(field, format, args...)
	return e
}

// Add appends a message. An empty field attaches the message to the form as a
// whole, which mirrors Django's non-field errors.
func (e *ValidationError) Add(field, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if field == "" {
		e.messages = append(e.messages, message)
		return
	}
	if e.fields == nil {
		e.fields = make(map[string][]string)
	}
	e.fields[field] = append(e.fields[field], message)
}

// Merge appends every message from other to e. It is safe to call with nil.
func (e *ValidationError) Merge(other *ValidationError) {
	if other == nil {
		return
	}
	e.messages = append(e.messages, other.messages...)
	for field, messages := range other.fields {
		for _, message := range messages {
			e.Add(field, "%s", message)
		}
	}
}

// Messages returns the non-field messages.
func (e *ValidationError) Messages() []string {
	return append([]string(nil), e.messages...)
}

// FieldMessages returns a copy of the messages grouped by field.
func (e *ValidationError) FieldMessages() map[string][]string {
	if len(e.fields) == 0 {
		return nil
	}
	out := make(map[string][]string, len(e.fields))
	for field, messages := range e.fields {
		out[field] = append([]string(nil), messages...)
	}
	return out
}

// HasField reports whether the error contains messages for field.
func (e *ValidationError) HasField(field string) bool {
	return len(e.fields[field]) > 0
}

// Len returns the total number of messages.
func (e *ValidationError) Len() int {
	n := len(e.messages)
	for _, messages := range e.fields {
		n += len(messages)
	}
	return n
}

// Empty reports whether the error carries no messages.
func (e *ValidationError) Empty() bool {
	return e.Len() == 0
}

// Error renders the messages in a stable order: non-field messages first and
// then field errors sorted by field name.
func (e *ValidationError) Error() string {
	if e.Empty() {
		return ErrValidationFailed.Error()
	}
	parts := make([]string, 0, e.Len())
	parts = append(parts, e.messages...)
	fields := make([]string, 0, len(e.fields))
	for field := range e.fields {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		for _, message := range e.fields[field] {
			parts = append(parts, field+": "+message)
		}
	}
	return ErrValidationFailed.Error() + ": " + strings.Join(parts, "; ")
}

// Is reports whether target is ErrValidationFailed.
func (e *ValidationError) Is(target error) bool {
	return target == ErrValidationFailed
}
