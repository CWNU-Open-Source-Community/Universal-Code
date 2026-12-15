// Package identitymigration owns the one-time conversion of the application's
// previous storage layout. Runtime lookups use only the resulting Home.
package identitymigration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/chatgptauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
)

const (
	DatabaseName  = homepath.DatabaseName
	oldDirectory  = homepath.PreviousDir
	oldDatabase   = "cyberagent.db"
	migrationLock = ".universal-code-migration.lock"
)

type migrateKeys func(ctx context.Context, oldKey, newKey, stage string, publish func(credential.Store) error) error

// ConfirmProvider is only invoked for a provider registered in the staged database.
type ConfirmProvider func(id, origin string) (bool, error)

// Prepare returns the actual Home, which may stay in place to protect checkpoint roots.
// It only looks for a sibling Home when using the default.
// An explicitly configured directory is upgraded in place.
func Prepare(ctx context.Context, home string, useDefault bool, confirm ConfirmProvider) (string, error) {
	if useDefault && strings.TrimSpace(os.Getenv("CYBERAGENT_HOME")) != "" {
		return "", errors.New("previous Home override detected: set UNIVERSAL_CODE_HOME to the absolute path of your existing data directory to upgrade in place, or remove the previous override to use the default Home")
	}
	return prepare(ctx, home, useDefault, func(ctx context.Context, oldKey, newKey, stage string, publish func(credential.Store) error) error {
		var keep credential.KeepCurrent
		if confirm != nil && stage != "" {
			keep = func(name string) (bool, error) {
				return confirmProviderConflict(ctx, stage, name, confirm)
			}
		}
		return credential.Migrate(ctx, oldKey, newKey, keep, publish)
	})
}

func prepare(ctx context.Context, home string, useDefault bool, keys migrateKeys) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	requested := home
	source := home
	if useDefault {
		previous := filepath.Join(filepath.Dir(home), oldDirectory)
		found, err := exists(previous, true)
		if err != nil {
			return "", err
		}
		if found {
			source = previous
		}
	}
	found, err := exists(home, true)
	if err != nil {
		return "", err
	}
	if source != home && found {
		return "", fmt.Errorf("both %s and %s exist; select one with UNIVERSAL_CODE_HOME to upgrade in place", source, home)
	}
	if source == home && !found {
		return home, nil
	}
	if busy, err := exists(filepath.Join(source, migrationLock), false); err != nil {
		return "", err
	} else if busy {
		return "", fmt.Errorf("Home migration in progress or interrupted; inspect %s before retrying", filepath.Join(source, migrationLock))
	}
	originals, err := databaseFiles(source, oldDatabase)
	if err != nil {
		return "", err
	}
	current, err := databaseFiles(source, DatabaseName)
	if err != nil {
		return "", err
	}
	if len(originals) == 0 && source == home {
		return home, nil
	}
	if len(current) != 0 {
		return "", fmt.Errorf("%s already exists in %s; refusing to replace or merge databases", DatabaseName, source)
	}
	lock, err := os.OpenFile(filepath.Join(source, migrationLock), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("lock Home for migration: %w", err)
	}
	location := source
	defer func() { _ = os.Remove(filepath.Join(location, migrationLock)) }()
	if err := lock.Close(); err != nil {
		return "", err
	}
	if source != home {
		if err := checkRelocation(ctx, source); err != nil {
			return "", inPlace(source, err)
		}
	}
	for _, path := range []string{"credentials", "credentials/chatgpt", "credentials/mcp", "credentials/chatgpt/accounts.enc"} {
		if _, err := exists(filepath.Join(source, path), !strings.HasSuffix(path, ".enc")); err != nil {
			return "", err
		}
	}
	var stage string
	var locked []*os.File
	release := func() {
		for _, f := range locked {
			_ = f.Close()
		}
		locked = nil
	}
	defer release()
	if len(originals) != 0 {
		tmp, err := os.MkdirTemp(source, ".universal-code-upgrade-*")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(filepath.Join(location, filepath.Base(tmp))) }()
		stage = filepath.Join(tmp, DatabaseName)
		for _, name := range originals {
			path := filepath.Join(source, name)
			f, err := openExclusive(path)
			if err != nil {
				return "", fmt.Errorf("cannot safely open %s; close other instances before migration: %w", path, err)
			}
			locked = append(locked, f)
			if err := copyFile(f, stage+strings.TrimPrefix(name, oldDatabase)); err != nil {
				return "", err
			}
		}
		err = upgradeDatabase(ctx, stage, source, home)
		if source != home && errors.Is(err, errCheckpointRoot) {
			// The path transaction rolled back. Keep the lock and private
			// snapshot, and bind the database and keys to the original home.
			home = source
			err = upgradeDatabase(ctx, stage, source, home)
		}
		if err != nil {
			return "", fmt.Errorf("prepare migrated SQLite database: %w", err)
		}
	}
	from := chatgptauth.Store{Dir: filepath.Join(source, "credentials", "chatgpt")}
	to := chatgptauth.Store{Dir: filepath.Join(home, "credentials", "chatgpt")}
	oldKey, err := from.SessionKeyName()
	if err != nil {
		return "", err
	}
	newKey, err := to.SessionKeyName()
	if err != nil {
		return "", err
	}
	err = keys(ctx, oldKey, newKey, stage, func(dest credential.Store) error {
		to.KeyStore = dest
		if err := to.VerifyMigration(from.Dir); err != nil {
			return fmt.Errorf("verify migrated ChatGPT registrations: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if files, err := databaseFiles(source, oldDatabase); err != nil || !slices.Equal(files, originals) {
			return errors.Join(errors.New("previous SQLite files changed during migration"), err)
		}
		if files, err := databaseFiles(source, DatabaseName); err != nil || len(files) != 0 {
			return errors.Join(errors.New("destination SQLite files appeared during migration"), err)
		}
		if requested != home {
			if found, err := exists(requested, true); err != nil || found {
				return errors.Join(errors.New("destination Home appeared during in-place migration"), err)
			}
		}
		// Publish only after the independent SQLite copy and keys are verified.
		// Retain the originals until the complete directory has moved.
		db := filepath.Join(source, DatabaseName)
		if stage != "" {
			if err := moveNew(stage, db); err != nil {
				return fmt.Errorf("install migrated database: %w", err)
			}
		}
		if source != home {
			// Windows denies directory moves while any descendant file
			// remains open, including our own read handles. The move will
			// also fail if another instance has opened a file in the interim.
			if runtime.GOOS == "windows" {
				release()
			}
			if err := moveNew(source, home); err != nil {
				if stage != "" {
					err = errors.Join(err, moveNew(db, stage))
				}
				return fmt.Errorf("move Home to %s: %w", home, err)
			}
			location = home
		}
		for _, name := range originals {
			if err := os.Remove(filepath.Join(location, name)); err != nil {
				return fmt.Errorf("migrated Home installed; remove previous SQLite files: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return home, nil
}

func exists(path string, directory bool) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return false, fmt.Errorf("unsafe Home entry %s: expected an unlinked directory or regular file", path)
	}
	return true, nil
}

func databaseFiles(home, name string) ([]string, error) {
	var files []string
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		found, err := exists(filepath.Join(home, name+suffix), false)
		if err != nil {
			return nil, err
		}
		if found {
			if len(files) == 0 && suffix != "" {
				return nil, fmt.Errorf("found %s without its database; refusing to start with an empty database", name+suffix)
			}
			files = append(files, name+suffix)
		}
	}
	return files, nil
}

func inPlace(source string, err error) error {
	return fmt.Errorf("%w; set UNIVERSAL_CODE_HOME to %s to upgrade in place", err, source)
}

func checkRelocation(ctx context.Context, source string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return fmt.Errorf("linked Home entry %s cannot be relocated", path)
		}
		parent := filepath.Dir(path)
		if strings.EqualFold(entry.Name(), ".git") && !entry.IsDir() ||
			strings.EqualFold(entry.Name(), "worktrees") && strings.EqualFold(filepath.Base(parent), ".git") ||
			parent == filepath.Join(source, "worktrees") || parent == filepath.Join(source, "drydocks") {
			return fmt.Errorf("managed worktree in %s cannot be relocated", source)
		}
		return nil
	})
}
