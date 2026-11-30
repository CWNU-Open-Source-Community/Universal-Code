package domain

import (
	"errors"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxPresentedFiles = 16

// Presented paths refer to files in the effective workspace of the recorded Run.
func ValidatePresentedFiles(paths []string) error {
	if len(paths) == 0 || len(paths) > MaxPresentedFiles {
		return errors.New("present requires between 1 and 16 workspace files")
	}
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, `\:`) ||
			utf8.RuneCountInString(path) > 512 || strings.ContainsFunc(path, unicode.IsControl) {
			return errors.New("present requires canonical workspace-relative file paths")
		}
		if seen[path] {
			return errors.New("present cannot repeat a file")
		}
		seen[path] = true
	}
	return nil
}
