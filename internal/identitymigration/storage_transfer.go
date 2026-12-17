package identitymigration

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/chatgptauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sqlitepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

// ApplyScheduled runs before opening the desktop database or either WebView.
// Return the original home on failure only if it is still the active profile.
func (p Profile) ApplyScheduled(ctx context.Context) (string, error) {
	loc, err := p.location()
	if errors.Is(err, ErrManagedHome) || (err == nil && loc.Pending == "") {
		return p.Home, nil
	}
	if err != nil && !errors.Is(err, ErrChanged) {
		return "", err
	}
	var active string
	err = p.withLocationLock(ctx, func() error {
		// Another launcher or the installer may have committed the move
		// between preparing the home and acquiring this lock.
		current, err := p.location()
		if errors.Is(err, ErrChanged) && current.Directory != "" && current.Pending == "" {
			active = current.Directory
			return nil
		}
		if err != nil {
			return err
		}
		if current.Pending == "" {
			active = p.Home
			return nil
		}
		if err := p.move(ctx, current, current.Pending, "", credential.NewSystemStore()); err != nil {
			if _, check := p.location(); check != nil {
				return errors.Join(err, check)
			}
			active = p.Home
			return err
		}
		active = current.Pending
		return nil
	})
	return active, err
}

// Install is the offline equivalent for the interactive installer. A workspace
// preference supplied here is written only to the verified migration copy.
func (p Profile) Install(ctx context.Context, target, work string) error {
	return p.withLocationLock(ctx, func() error {
		loc, err := p.location()
		if err != nil {
			return err
		}
		if loc.Pending != "" && !SameFolder(loc.Pending, target) {
			return ErrChanged
		}
		return p.move(ctx, loc, filepath.Clean(target), work, credential.NewSystemStore())
	})
}

func (p Profile) move(ctx context.Context, loc homepath.Location, target, work string, keys credential.Store) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.CheckDestination(target, work); err != nil {
		return err
	}
	if _, err := LocalFolder(p.Home); err != nil {
		return err
	}
	if work != "" {
		if err := p.CheckWorkspace(work); err != nil {
			return err
		}
	}
	// A native selection must still identify the same directory at next start.
	if loc.Pending != "" {
		id, err := directoryIdentity(target)
		if err != nil || id != loc.PendingID {
			return ErrChanged
		}
	}
	old, err := databaseFiles(p.Home, oldDatabase)
	if err != nil || len(old) > 0 {
		return errors.Join(ErrChanged, err)
	}
	names, err := databaseFiles(p.Home, DatabaseName)
	if err != nil {
		return err
	}
	if len(names) == 0 && (loc.Pending != "" || loc.Directory != "") {
		return ErrChanged
	}
	var locked []*os.File
	defer func() {
		for _, f := range locked {
			_ = f.Close()
		}
	}()
	for _, name := range names {
		f, err := openExclusive(filepath.Join(p.Home, name))
		if err != nil {
			return errors.Join(ErrInUse, err)
		}
		locked = append(locked, f)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(target), ".universal-code-move-*")
	if err != nil {
		return err
	}
	defer func() {
		if staging != "" {
			_ = os.RemoveAll(staging)
		}
	}()
	if err := restrictProfile(staging); err != nil {
		return err
	}
	for i, f := range locked {
		if err := copyFile(f, filepath.Join(staging, names[i])); err != nil {
			return err
		}
	}
	if err := p.prepareDatabase(ctx, staging, target, work, len(names) > 0); err != nil {
		return err
	}
	if err := copyProfileFiles(ctx, p.Home, staging); err != nil {
		return err
	}
	id, err := homepath.Mark(staging)
	if err != nil {
		return err
	}
	if changed, err := databaseFiles(p.Home, DatabaseName); err != nil || !slices.Equal(changed, names) {
		return errors.Join(ErrChanged, err)
	}
	if err := p.CheckDestination(target, work); err != nil {
		return err
	}
	if loc.Pending != "" {
		current, err := directoryIdentity(target)
		if err != nil || current != loc.PendingID {
			return ErrChanged
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := copySessionKey(ctx, keys, p.Home, staging, target); err != nil {
		return err
	}
	if err := publishProfile(staging, target); err != nil {
		return err
	}
	staging = ""
	// Only this final atomic write changes what future launches will use.
	// Always retain the original database, including its journal, for rollback.
	return homepath.Save(p.UserRoot, loc, homepath.Location{Directory: target, ID: id})
}

// Publish by renaming a private sibling on the destination volume. A user
// may have created the empty directory through the native folder picker.
func publishProfile(stage, target string) error {
	empty := stage + ".empty"
	if err := moveNew(target, empty); err == nil {
		entries, err := os.ReadDir(empty)
		if err != nil || len(entries) != 0 {
			return errors.Join(ErrNonempty, err, moveNew(empty, target))
		}
		if err := moveNew(stage, target); err != nil {
			return errors.Join(err, moveNew(empty, target))
		}
		_ = os.Remove(empty)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return moveNew(stage, target)
}

func (p Profile) prepareDatabase(ctx context.Context, stage, target, work string, existing bool) error {
	path := filepath.Join(stage, DatabaseName)
	if existing {
		if err := checkSQLite(ctx, path); err != nil {
			return err
		}
	}
	// Open the private copy with the production schema before promoting it.
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	err = func() error {
		manager := workspace.ProjectlessManager{Store: s}
		if work != "" {
			if err := os.MkdirAll(work, 0700); err != nil {
				return err
			}
			if _, err := manager.SetDirectory(ctx, work); err != nil {
				return err
			}
		}
		current, err := manager.Directory(ctx)
		if err != nil {
			return err
		}
		return SeparateFolders(current.DirectoryPath, target)
	}()
	if err = errors.Join(err, s.Close()); err != nil {
		return err
	}
	if existing {
		db, err := sql.Open("sqlite3", sqlitepath.URI(path)+"?mode=rw")
		if err != nil {
			return err
		}
		if err = checkRegisteredRoots(ctx, db, target); err == nil {
			err = store.PreserveProfileScope(ctx, db, filepath.Join(p.Home, DatabaseName), filepath.Join(target, DatabaseName))
		}
		if err = errors.Join(err, db.Close()); err != nil {
			return err
		}
	}
	return checkSQLite(ctx, path)
}

// CheckRegisteredWorkspaces is a read-only preflight for the picker and
// installer. Check again against the isolated snapshot beside the new data:
// projects may have been opened between choosing the folder and restarting.
func (p Profile) CheckRegisteredWorkspaces(ctx context.Context, target string) error {
	path := filepath.Join(p.Home, DatabaseName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || linked(info) {
		return ErrUnsafeLocation
	}
	options := "?mode=ro&_query_only=1&_busy_timeout=1500"
	if _, err := os.Stat(path + "-wal"); errors.Is(err, os.ErrNotExist) {
		options += "&immutable=1"
	}
	db, err := sql.Open("sqlite3", sqlitepath.URI(path)+options)
	if err != nil {
		return err
	}
	defer db.Close()
	return checkRegisteredRoots(ctx, db, target)
}

func checkRegisteredRoots(ctx context.Context, db *sql.DB, target string) error {
	// The installer also runs this read-only check before schema v217
	// introduces reservations for not-yet-created local workspaces.
	var hasAllocations bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='projectless_workspace_allocations')").Scan(&hasAllocations); err != nil {
		return err
	}
	query := "SELECT root_path FROM workspaces"
	if hasAllocations {
		query += " UNION ALL SELECT root_path FROM projectless_workspace_allocations"
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var root string
		if err := rows.Scan(&root); err != nil {
			return err
		}
		if err := SeparateFolders(root, target); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Copy only product-owned state. Working trees, user files and sandbox scratch
// roots remain in place, including roots bound to existing undo checkpoints.
func copyProfileFiles(ctx context.Context, source, stage string) error {
	for _, name := range []string{
		"desktop-terminal.json", "desktop-verification.json", "sandbox-environment.json", "code-intel.json",
		"credentials", "hooks.d", "plugins", "skill-registry", "office", "webview2", "shared-browser", "backups", "sbx-owned",
	} {
		root := filepath.Join(source, name)
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if linked(info) || (!info.Mode().IsRegular() && !info.IsDir()) {
				return ErrUnsafeLocation
			}
			rel, err := filepath.Rel(source, path)
			if err != nil || !filepath.IsLocal(rel) {
				return ErrUnsafeLocation
			}
			dest := filepath.Join(stage, rel)
			if entry.IsDir() {
				return os.Mkdir(dest, 0700)
			}
			return copyVerified(path, dest, info)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func copyVerified(source, dest string, original os.FileInfo) error {
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(original, now) {
		return ErrChanged
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, digest), f)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	copy, err := os.Open(dest)
	if err != nil {
		return err
	}
	defer copy.Close()
	check := sha256.New()
	if _, err = io.Copy(check, copy); err != nil {
		return err
	}
	now, err = f.Stat()
	if err != nil || now.Size() != n || original.Size() != n || !original.ModTime().Equal(now.ModTime()) || !slices.Equal(digest.Sum(nil), check.Sum(nil)) {
		return ErrChanged
	}
	return nil
}

// Only the encrypted session key is scoped by path. Provider and MCP
// credentials keep their existing OS bindings and are never exported.
func copySessionKey(ctx context.Context, keys credential.Store, source, stage, target string) error {
	dir := func(root string) string { return filepath.Join(root, "credentials", "chatgpt") }
	if _, err := os.Stat(filepath.Join(dir(stage), "accounts.enc")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	from := chatgptauth.Store{Dir: dir(source), KeyStore: keys}
	to := chatgptauth.Store{Dir: dir(target), KeyStore: keys}
	if err := from.VerifyMigration(dir(stage)); err != nil {
		return err
	}
	old, err := from.SessionKeyName()
	if err != nil {
		return err
	}
	next, err := to.SessionKeyName()
	if err != nil {
		return err
	}
	value, ok, err := keys.Get(ctx, old)
	if err != nil || !ok {
		return errors.New("session key unavailable")
	}
	current, exists, err := keys.Get(ctx, next)
	if err != nil {
		return err
	}
	if exists && current != value {
		return errors.New("destination has a different session key")
	}
	if !exists {
		if err = keys.Put(ctx, next, value); err != nil {
			return err
		}
	}
	return to.VerifyMigration(dir(stage))
}
