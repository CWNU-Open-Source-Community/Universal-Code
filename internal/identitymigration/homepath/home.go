// Package homepath resolves the data directory for callers that must not run a migration.
package homepath

import (
	"errors"
	"os"
	"path/filepath"
)

const (
	PreviousDir  = ".cyberagent-workbench"
	DatabaseName = "universal-code.db"
)

// detected also finds an installation upgraded in place to preserve checkpoint
// roots. Never follow a linked directory or infer a choice between two homes.
// Startup validates the selected directory and rejects conflicting files.
func detected(root string) string {
	home := filepath.Join(root, ".universal-code")
	if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
		return home
	}
	previous := filepath.Join(root, PreviousDir)
	if info, err := os.Lstat(previous); err != nil || !info.IsDir() {
		return home
	}
	if info, err := os.Lstat(filepath.Join(previous, DatabaseName)); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		return previous
	}
	return home
}
