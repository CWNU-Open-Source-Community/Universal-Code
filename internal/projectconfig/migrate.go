package projectconfig

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A read-only preview must never rename files or treat an older restriction
// as a missing configuration. Require a separate, explicit workspace write.
func requireCurrentDirectory(directory string) error {
	if _, err := os.Lstat(filepath.Join(directory, previousConfigDir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("project settings need migration: run universal-code project-config migrate <directory> in the affected directory")
}

// MigrateDirectory moves one explicitly selected project's settings and
// instructions together. It never merges directories or follows a link.
// Keep the move atomic. Exclusion readers also check the former path, so
// pinned snapshots, existing migrations and parent rules stay effective
// without rewriting user-authored YAML or ignore files.
func MigrateDirectory(ctx context.Context, directory string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	root, _, _, _, err := instructionBoundary(directory, ".")
	if err != nil {
		return false, err
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer handle.Close()
	before, err := handle.Lstat(previousConfigDir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = validateInstructionDirectoryChain(root, filepath.Join(root, previousConfigDir)); err != nil {
		return false, err
	}
	if _, err = handle.Lstat(ConfigDirName); err == nil {
		return false, errors.New("both project settings directories exist; resolve the conflict before migration")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	if err = handle.Rename(previousConfigDir, ConfigDirName); err != nil {
		return false, fmt.Errorf("move project settings: %w", err)
	}
	after, err := handle.Lstat(ConfigDirName)
	if err != nil || !os.SameFile(before, after) {
		return false, errors.New("project settings identity changed during migration")
	}
	return true, nil
}
