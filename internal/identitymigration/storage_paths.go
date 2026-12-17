package identitymigration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/privatefile"
)

var (
	ErrLocationOverlap = errors.New("storage locations overlap")
	ErrNonempty        = errors.New("choose an empty application data folder")
	ErrUnsafeLocation  = errors.New("choose a local folder without links")
	ErrChanged         = errors.New("selected location changed")
	ErrInUse           = errors.New("application data still in use")
	ErrManagedHome     = errors.New("application data location is managed by the environment")
)

// Normalize an existing prefix without ever following a reparse point into
// another tree. The installer may refer to a directory not yet created.
func LocalFolder(value string) (string, error) {
	if !filepath.IsAbs(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return "", ErrUnsafeLocation
	}
	folder := filepath.Clean(value)
	if filepath.Dir(folder) == folder || (runtime.GOOS == "windows" && len(filepath.VolumeName(folder)) != 2) {
		return "", ErrUnsafeLocation
	}
	rest := strings.TrimLeft(value[len(filepath.VolumeName(value)):], "\\/")
	if !filepath.IsLocal(rest) {
		return "", ErrUnsafeLocation
	}
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." || part == "." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.ContainsAny(part, ":*?\"<>|") {
			return "", ErrUnsafeLocation
		}
	}
	if !localVolume(folder) {
		return "", ErrUnsafeLocation
	}
	for dir := folder; ; dir = filepath.Dir(dir) {
		fi, err := os.Lstat(dir)
		if err == nil {
			if !fi.IsDir() || linked(fi) {
				return "", ErrUnsafeLocation
			}
		} else if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", ErrUnsafeLocation
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return folder, nil
}

// Windows can supply an 8.3 name while the workspace picker stores the long
// path. Expand only the existing, link-free prefix for comparisons. The rest
// may not exist yet, and recorded paths must retain their original spelling.
func comparisonFolder(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS != "windows" || !strings.Contains(path, "~") {
		return path
	}
	if _, err := LocalFolder(path); err != nil {
		return path
	}
	for dir := path; filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		long, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return long + path[len(dir):]
		}
		if !errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	return path
}

// SameFolder compares storage paths without changing the selected location.
func SameFolder(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(comparisonFolder(a), comparisonFolder(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func containsFolder(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func SeparateFolders(first, second string) error {
	if first == "" || second == "" {
		return nil
	}
	first, second = comparisonFolder(first), comparisonFolder(second)
	if containsFolder(first, second) || containsFolder(second, first) {
		return ErrLocationOverlap
	}
	return nil
}

type Profile struct {
	UserRoot   string
	Home       string
	InstallDir string
}

func (p Profile) location() (homepath.Location, error) {
	if strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME")) != "" {
		return homepath.Location{}, ErrManagedHome
	}
	loc, err := homepath.Load(p.UserRoot)
	if err != nil {
		return loc, err
	}
	if !filepath.IsAbs(p.UserRoot) || !SameFolder(loc.Home(p.UserRoot), p.Home) {
		return loc, ErrChanged
	}
	return loc, nil
}

func (p Profile) CheckDestination(target, work string) error {
	if _, err := p.location(); err != nil {
		return err
	}
	target, err := LocalFolder(target)
	if err != nil {
		return err
	}
	for _, v := range []string{p.Home, p.InstallDir, work} {
		if err := SeparateFolders(target, v); err != nil {
			return err
		}
	}
	if containsFolder(comparisonFolder(target), comparisonFolder(p.UserRoot)) {
		return ErrLocationOverlap
	}
	items, err := os.ReadDir(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(items) > 0 {
		return ErrNonempty
	}
	return nil
}

func (p Profile) CheckWorkspace(target string) error {
	dir, err := LocalFolder(target)
	if err != nil {
		return err
	}
	for _, path := range []string{p.Home, p.InstallDir} {
		if err := SeparateFolders(dir, path); err != nil {
			return err
		}
	}
	if strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME")) == "" {
		loc, err := p.location()
		if err != nil {
			return err
		}
		return SeparateFolders(dir, loc.Pending)
	}
	return nil
}

// Keep the lock outside both the source and destination. The selector itself
// is atomically replaced, so locking its file would not serialize its writers.
func (p Profile) withLocationLock(ctx context.Context, fn func() error) error {
	if !filepath.IsAbs(p.UserRoot) {
		return ErrChanged
	}
	path := filepath.Join(p.UserRoot, ".universal-code-location.lock")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || linked(info) {
			return ErrUnsafeLocation
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return privatefile.WithLock(ctx, path, fn)
}

// Schedule only records intent. The database and WebView are both closed
// when the next desktop process performs the actual transfer.
func (p Profile) Schedule(ctx context.Context, target, work string) error {
	before, err := p.location()
	if err != nil {
		return err
	}
	after := before
	after.Pending, after.PendingID = "", ""
	if target != "" {
		if err := p.CheckDestination(target, work); err != nil {
			return err
		}
		after.Pending = filepath.Clean(target)
		after.PendingID, err = directoryIdentity(target)
		if err != nil {
			return err
		}
	}
	return p.withLocationLock(ctx, func() error {
		return homepath.Save(p.UserRoot, before, after)
	})
}
