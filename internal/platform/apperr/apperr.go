// Package apperr holds the typed errors services return; adapters map them to status codes.
package apperr

import (
	"errors"
	"strings"
	"unicode"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrForbidden   = errors.New("forbidden")
	ErrRateLimited = errors.New("rate limited")
	ErrConflict    = errors.New("conflict") // changed elsewhere since the caller read it
	ErrGone        = errors.New("gone")     // deleted for good; never comes back
)

type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Msg }

func Invalid(field, msg string) error { return &ValidationError{Field: field, Msg: msg} }

// Fields maps each field to its first message, through errors.Join; nil when err holds no ValidationError.
func Fields(err error) map[string]string {
	var out map[string]string
	var walk func(error)
	walk = func(e error) {
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, x := range j.Unwrap() {
				walk(x)
			}
			return
		}
		var ve *ValidationError
		if errors.As(e, &ve) {
			if out == nil {
				out = map[string]string{}
			}
			if _, dup := out[ve.Field]; !dup {
				out[ve.Field] = ve.Msg
			}
		}
	}
	walk(err)
	return out
}

// Reason turns a refusal like "forbidden: this read is full" into a sentence, or "" for a plain one.
func Reason(err error) string {
	msg, ok := strings.CutPrefix(err.Error(), ErrForbidden.Error()+": ")
	if !errors.Is(err, ErrForbidden) || !ok {
		return ""
	}
	r := []rune(msg)
	r[0] = unicode.ToUpper(r[0])
	return string(r) + "."
}
