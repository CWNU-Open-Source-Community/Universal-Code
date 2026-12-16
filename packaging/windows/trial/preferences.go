//go:build windows

// Windows-only companion for the local trial installer. Not installed with the app.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/app"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sqlitepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func main() { os.Exit(run(os.Args[1:])) }

// Opening or cancelling Setup must not initialize, migrate or change the profile.
func current(ctx context.Context) (string, error) {
	home := app.DefaultHome()
	if !filepath.IsAbs(home) {
		return "", errors.New("invalid home")
	}
	dbfile := filepath.Join(home, homepath.DatabaseName)
	st, err := os.Lstat(dbfile)
	if os.IsNotExist(err) {
		return workspace.DefaultProjectlessDirectory()
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return "", errors.New("invalid database")
	}
	opt := "?mode=ro&_query_only=1&_busy_timeout=1500"
	// Do not create an empty WAL or shared memory file on a closed clean profile.
	if _, err := os.Stat(dbfile + "-wal"); os.IsNotExist(err) {
		opt += "&immutable=1"
	}
	db, err := sql.Open("sqlite3", sqlitepath.URI(dbfile)+opt)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var path string
	err = db.QueryRowContext(ctx, "SELECT value FROM provider_setting WHERE key=?", workspace.ProjectlessDirectorySetting).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.DefaultProjectlessDirectory()
	}
	if err != nil || !filepath.IsAbs(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", errors.New("could not get current folder")
	}
	return path, nil
}

func pathForCheck(s string) (string, error) { return identitymigration.LocalFolder(s) }
func within(a, b string) bool {
	r, err := filepath.Rel(a, b)
	return err == nil && (r == "." || filepath.IsLocal(r))
}

// Relocation is opt-in. Leave the previous release in a separate subdirectory,
// never execute its uninstaller or rename a folder containing the user's files.
func archive(old, next, uninstaller string) int {
	a, e := pathForCheck(old)
	if e != nil {
		return 21
	}
	b, e := pathForCheck(next)
	if e != nil {
		return 21
	}
	x, e := os.Stat(a)
	if e != nil {
		return 21
	}
	y, e := os.Stat(b)
	if e != nil {
		return 21
	}
	if os.SameFile(x, y) {
		return 0
	}
	if within(a, b) || within(b, a) {
		return 21
	}
	name := strings.ToLower(filepath.Base(uninstaller))
	if !strings.EqualFold(filepath.Dir(uninstaller), filepath.Clean(old)) || len(name) != 12 ||
		!strings.HasPrefix(name, "unins") || !strings.HasSuffix(name, ".exe") || strings.Trim(name[5:8], "0123456789") != "" {
		return 21
	}
	files := []string{"Universal-Code.exe", "release-metadata.json", "windows-compatibility.json", "LOCAL-TEST-GUIDE.txt", name, name[:8] + ".dat"}
	for i, n := range files {
		f, err := os.Lstat(filepath.Join(a, n))
		if err != nil || !f.Mode().IsRegular() {
			return 21
		}
		if i < 4 {
			g, err := os.Lstat(filepath.Join(b, n))
			if err != nil || !g.Mode().IsRegular() || os.SameFile(f, g) {
				return 21
			}
		}
	}
	meta, err := os.ReadFile(filepath.Join(a, files[1]))
	if err != nil {
		return 21
	}
	var release struct {
		Protocol string `json:"protocol_version"`
		Binary   string `json:"binary_name"`
		Digest   string `json:"sha256"`
		Guide    string `json:"local_test_guide_sha256"`
	}
	if json.Unmarshal(meta, &release) != nil || release.Protocol != "portable_release_metadata.v1" || release.Binary != files[0] {
		return 21
	}
	matches := func(n, want string) bool {
		f, err := os.Open(filepath.Join(a, n))
		if err != nil {
			return false
		}
		defer f.Close()
		h := sha256.New()
		_, err = io.Copy(h, f)
		return err == nil && strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want)
	}
	var compat struct {
		Protocol string `json:"protocol_version"`
		Binary   string `json:"binary_name"`
		Digest   string `json:"sha256"`
	}
	data, err := os.ReadFile(filepath.Join(a, files[2]))
	if err != nil || json.Unmarshal(data, &compat) != nil || compat.Protocol != "windows_portable_compatibility.v1" || compat.Binary != release.Binary || compat.Digest != release.Digest || !matches(files[0], release.Digest) || !matches(files[3], release.Guide) {
		return 21
	}
	backup, err := os.MkdirTemp(a, "安装前备份-")
	if err != nil {
		return 21
	}
	for i, n := range files {
		target := n
		if i == 4 {
			target += ".bak"
		} // Never present the previous uninstaller as the active one.
		if err = os.Rename(filepath.Join(a, n), filepath.Join(backup, target)); err != nil {
			for j := i - 1; j >= 0; j-- {
				src := files[j]
				if j == 4 {
					src += ".bak"
				}
				dst := filepath.Join(a, files[j])
				if _, e := os.Lstat(dst); os.IsNotExist(e) {
					_ = os.Rename(filepath.Join(backup, src), dst)
				}
			}
			return 22
		}
	}
	return 0
}

func run(args []string) int {
	if len(args) != 2 {
		return 2
	}
	root, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(root) {
		return 10
	}
	managed := "automatic"
	if strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME")) != "" {
		managed = "managed"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if args[0] == "inspect" {
		path, err := current(ctx)
		if err != nil {
			return 10
		}
		out, err := os.OpenFile(args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return 11
		}
		_, err = out.WriteString("\ufeff" + path + "\r\n" + app.DefaultHome() + "\r\n" + managed + "\r\n")
		if err2 := out.Close(); err != nil || err2 != nil {
			return 11
		}
		return 0
	}
	if args[0] != "check" && args[0] != "apply" && args[0] != "archive" {
		return 2
	}
	contents, err := os.ReadFile(args[1])
	if err != nil {
		return 2
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(strings.TrimPrefix(string(contents), "\ufeff"), "\r\n", "\n"), "\n"), "\n")
	if args[0] == "archive" && len(lines) == 3 {
		return archive(lines[0], lines[1], lines[2])
	}
	if len(lines) != 6 {
		return 2
	}
	install, selected, original := lines[0], lines[1], lines[2]
	dir, err := pathForCheck(install)
	if err != nil {
		return 12
	}
	chats, err := pathForCheck(selected)
	if err != nil {
		return 13
	}
	profile, err := pathForCheck(app.DefaultHome())
	if err != nil {
		return 10
	}
	if within(dir, chats) || within(chats, dir) {
		return 14
	}
	if within(profile, dir) || within(dir, profile) || within(profile, chats) || within(chats, profile) {
		return 15
	}
	if old := lines[3]; old != "" && !strings.EqualFold(filepath.Clean(install), filepath.Clean(old)) {
		prior, e := pathForCheck(old)
		if e == nil && (within(prior, dir) || within(dir, prior)) {
			return 19
		}
	}
	if !strings.EqualFold(filepath.Clean(lines[5]), profile) {
		return 16
	}
	dataPath, e := pathForCheck(lines[4])
	if e != nil {
		return 20
	}
	if within(dataPath, dir) || within(dir, dataPath) || within(dataPath, chats) || within(chats, dataPath) {
		return 15
	}
	changeData := !strings.EqualFold(dataPath, profile)
	changeWork := !strings.EqualFold(chats, filepath.Clean(original))
	prefs := identitymigration.Profile{UserRoot: root, Home: profile, InstallDir: dir}
	if changeData {
		if managed == "managed" {
			return 26
		}
		if old := lines[3]; old != "" && identitymigration.SeparateFolders(dataPath, old) != nil {
			return 15
		}
		if err := prefs.CheckDestination(dataPath, chats); err != nil {
			return classify(err)
		}
		if err := prefs.CheckRegisteredWorkspaces(ctx, dataPath); err != nil {
			return classify(err)
		}
		loc, e := homepath.Load(root)
		if e != nil {
			return 10
		}
		if loc.Pending != "" && !strings.EqualFold(dataPath, loc.Pending) {
			return 27
		}
	}
	if changeWork {
		if err := prefs.CheckWorkspace(chats); err != nil {
			return classify(err)
		}
	}
	if !changeData && !changeWork {
		return 0
	}
	existing, err := current(ctx)
	if err != nil {
		return 10
	}
	if !strings.EqualFold(filepath.Clean(existing), filepath.Clean(original)) {
		return 16
	}
	if args[0] == "check" {
		return 0
	}
	// Commit only after the user has confirmed the review page.
	home, err := app.PrepareHome(ctx)
	if err != nil {
		return 10
	}
	if !strings.EqualFold(home, profile) {
		return 16
	}
	if changeData {
		newWork := ""
		if changeWork {
			newWork = chats
		}
		if err := prefs.Install(ctx, dataPath, newWork); err != nil {
			return classify(err)
		}
		return 0
	}
	if err = os.MkdirAll(selected, 0700); err != nil {
		return 17
	}
	if _, err = workspace.ResolveImportDirectory(selected); err != nil {
		return 13
	}
	data, err := store.Open(filepath.Join(home, homepath.DatabaseName))
	if err != nil {
		return 18
	}
	defer data.Close()
	manager := workspace.ProjectlessManager{Store: data}
	now, err := manager.Directory(ctx)
	if err != nil {
		return 18
	}
	if !strings.EqualFold(filepath.Clean(now.DirectoryPath), filepath.Clean(original)) {
		return 16
	}
	saved, err := manager.SetDirectory(ctx, selected)
	if err != nil {
		return 18
	}
	actual, err := pathForCheck(saved.DirectoryPath)
	if err != nil || !strings.EqualFold(actual, chats) {
		return 18
	}
	return 0
}

func classify(err error) int {
	switch {
	case errors.Is(err, identitymigration.ErrNonempty):
		return 23
	case errors.Is(err, identitymigration.ErrLocationOverlap):
		return 15
	case errors.Is(err, identitymigration.ErrChanged):
		return 16
	case errors.Is(err, identitymigration.ErrInUse):
		return 24
	case errors.Is(err, identitymigration.ErrUnsafeLocation):
		return 20
	case errors.Is(err, identitymigration.ErrManagedHome):
		return 26
	default:
		return 25
	}
}
