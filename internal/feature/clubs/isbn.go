package clubs

import (
	"regexp"
	"strings"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

var isbnRe = regexp.MustCompile(`^(\d{9}[\dX]|\d{13})$`)

// NormISBN removes spaces and dashes and accepts 10 or 13 digits (an ISBN-10 can end in X).
func NormISBN(s string) (string, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
	if !isbnRe.MatchString(s) {
		return "", apperr.Invalid("isbn", "An ISBN has 10 or 13 digits")
	}
	return s, nil
}
