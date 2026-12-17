//go:build windows || linux

package identitymigration

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func testProfile(t *testing.T) Profile {
	t.Helper()
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	root := t.TempDir()
	return Profile{UserRoot: root, Home: homepath.Default(root), InstallDir: filepath.Join(root, "Program")}
}

func TestStorageSetupAndScheduledMoves(t *testing.T) {
	p := testProfile(t)
	ctx := t.Context()
	first := filepath.Join(p.UserRoot, "私人 数据")
	chats := filepath.Join(p.UserRoot, "新建工作区")
	if err := p.Install(ctx, first, chats); err != nil {
		t.Fatal(err)
	}
	wantChats, err := filepath.EvalSymlinks(chats)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Home); !os.IsNotExist(err) {
		t.Fatal("custom first install created a default database", err)
	}
	p.Home = first
	db, err := store.Open(filepath.Join(first, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	id := db.DataStoreID()
	if err := db.SetProviderSetting(ctx, "testing", "saved"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(first, "desktop-terminal.json"), []byte("test file"))
	write(t, filepath.Join(first, "sandbox-environment.json"), []byte("environment"))
	write(t, filepath.Join(first, "skill-registry", "objects", "skill.zip"), []byte("package"))
	write(t, filepath.Join(first, "webview2", "子目录", "example"), []byte("local history"))
	write(t, filepath.Join(first, "workspaces", "locked", "demo"), []byte("keep"))
	for range 2 {
		dest := t.TempDir()
		if err := p.Schedule(ctx, dest, chats); err != nil {
			t.Fatal(err)
		}
		if homepath.Default(p.UserRoot) != p.Home {
			t.Fatal("moved before restart")
		}
		moved, err := p.ApplyScheduled(ctx)
		if err != nil || moved != dest || homepath.Default(p.UserRoot) != dest {
			t.Fatalf("profile not selected: %s %v", moved, err)
		}
		if _, err := os.Stat(filepath.Join(dest, "workspaces")); !os.IsNotExist(err) {
			t.Fatal("copied managed workspace")
		}
		for _, path := range []string{"desktop-terminal.json", "sandbox-environment.json", filepath.Join("skill-registry", "objects", "skill.zip"), filepath.Join("webview2", "子目录", "example")} {
			if _, err := os.Stat(filepath.Join(dest, path)); err != nil {
				t.Fatal("missing profile entry", err)
			}
		}
		next, err := store.Open(filepath.Join(dest, DatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		if next.DataStoreID() != id {
			t.Fatal("changed recovery namespace")
		}
		if got, found, err := next.GetProviderSetting(ctx, "testing"); err != nil || !found || got != "saved" {
			t.Fatal("lost setting", err)
		}
		current, err := (workspace.ProjectlessManager{Store: next}).Directory(ctx)
		if err != nil || current.DirectoryPath != wantChats {
			_ = next.Close()
			t.Fatalf("workspace after migration: got %q, want %q, err=%v", current.DirectoryPath, wantChats, err)
		}
		if err := next.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(p.Home, DatabaseName)); err != nil {
			t.Fatal("lost backup")
		}
		p.Home = dest
	}
	if err := os.Rename(p.Home, p.Home+".offline"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(p.Home+".offline", p.Home)
	if homepath.Default(p.UserRoot) != "" {
		t.Fatal("silently fell back to an old database")
	}
}

func TestStorageRefusesUnsafeOrOccupiedLocation(t *testing.T) {
	p := testProfile(t)
	work := filepath.Join(p.UserRoot, "chats")
	for _, dir := range []string{p.InstallDir, filepath.Join(p.Home, "nested"), p.Home, work, p.UserRoot, "relative"} {
		if err := p.CheckDestination(dir, work); err == nil {
			t.Fatalf("allowed %q", dir)
		}
	}
	target := t.TempDir()
	write(t, filepath.Join(target, "readme"), []byte("keep"))
	if err := p.Schedule(t.Context(), target, work); !errors.Is(err, ErrNonempty) {
		t.Fatal(err)
	}
	t.Setenv("UNIVERSAL_CODE_HOME", p.Home)
	if err := p.Install(t.Context(), t.TempDir(), ""); !errors.Is(err, ErrManagedHome) {
		t.Fatal(err)
	}
}

func TestStorageConcurrentLaunchersUseCommittedHome(t *testing.T) {
	p := testProfile(t)
	db, err := store.Open(filepath.Join(p.Home, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := p.Schedule(t.Context(), dest, ""); err != nil {
		t.Fatal(err)
	}
	// All three callers prepared the old path. Two race on the pending move
	// and the last arrives after the selector has been published.
	type result struct {
		home string
		err  error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			home, err := p.ApplyScheduled(t.Context())
			results <- result{home, err}
		}()
	}
	for range 2 {
		if got := <-results; got.err != nil || got.home != dest {
			t.Errorf("concurrent launch: %+v", got)
		}
	}
	if got, err := p.ApplyScheduled(t.Context()); err != nil || got != dest {
		t.Fatalf("late launch: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(p.Home, DatabaseName)); err != nil {
		t.Fatal("original database not retained", err)
	}
}

func TestStorageCorruptSelectionNeverOpensDefault(t *testing.T) {
	p := testProfile(t)
	write(t, filepath.Join(p.UserRoot, ".universal-code-location.json"), []byte("null"))
	if home, err := p.ApplyScheduled(t.Context()); home != "" || !errors.Is(err, homepath.ErrUnavailable) {
		t.Fatalf("invalid selector returned %q, %v", home, err)
	}
}

func TestStoragePreflightBeforeWorkspaceReservations(t *testing.T) {
	p := testProfile(t)
	if err := os.MkdirAll(p.Home, 0700); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	db := database(t, filepath.Join(p.Home, DatabaseName))
	query(t, db, "CREATE TABLE workspaces (root_path TEXT)")
	query(t, db, "INSERT INTO workspaces VALUES (?)", root)
	if err := p.CheckRegisteredWorkspaces(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckRegisteredWorkspaces(t.Context(), root); !errors.Is(err, ErrLocationOverlap) {
		t.Fatalf("existing workspace not protected: %v", err)
	}
}

func TestStorageRefusesNewlyRegisteredProject(t *testing.T) {
	ctx := t.Context()
	p := testProfile(t)
	db, err := store.Open(filepath.Join(p.Home, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	dest := filepath.Join(root, "empty")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckRegisteredWorkspaces(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if err := p.Schedule(ctx, dest, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkspace(ctx, store.WorkspaceRecord{ID: "ws-registered", Name: "project", RootPath: root}); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckRegisteredWorkspaces(ctx, dest); !errors.Is(err, ErrLocationOverlap) {
		t.Fatalf("preflight allowed a project subfolder: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyScheduled(ctx); !errors.Is(err, ErrLocationOverlap) {
		t.Fatalf("did not recheck project: %v", err)
	}
	if items, err := os.ReadDir(dest); err != nil || len(items) != 0 || homepath.Default(p.UserRoot) != p.Home {
		t.Fatal("profile published inside a project")
	}
}

func TestStorageCancelBusyAndLateConflict(t *testing.T) {
	ctx := t.Context()
	p := testProfile(t)
	db, err := store.Open(filepath.Join(p.Home, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dest := t.TempDir()
	if err := p.Schedule(ctx, dest, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyScheduled(ctx); !errors.Is(err, ErrInUse) {
		t.Fatalf("live database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dest, "existing"), []byte("keep"))
	if home, err := p.ApplyScheduled(ctx); home != p.Home || !errors.Is(err, ErrNonempty) {
		t.Fatalf("failed move must leave the selected profile usable: %q %v", home, err)
	}
	if err := p.Schedule(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	if p.Home != homepath.Default(p.UserRoot) {
		t.Fatal("source changed")
	}
	if got, err := p.ApplyScheduled(ctx); err != nil || got != p.Home {
		t.Fatal("cancelled selection ran", err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "existing")); err != nil || string(data) != "keep" {
		t.Fatal("overwrote destination")
	}
}

func TestStorageReplacedTargetAndCorruptSource(t *testing.T) {
	p := testProfile(t)
	write(t, filepath.Join(p.Home, DatabaseName), []byte("bad SQLite"))
	parent := t.TempDir()
	dest := filepath.Join(parent, "target")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.Schedule(t.Context(), dest, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dest, dest+"-changed"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyScheduled(t.Context()); !errors.Is(err, ErrChanged) {
		t.Fatal("replaced target accepted", err)
	}
	if err := p.Schedule(t.Context(), dest, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyScheduled(t.Context()); err == nil {
		t.Fatal("corrupt database migrated")
	}
	if p.Home != homepath.Default(p.UserRoot) {
		t.Fatal("source changed")
	}
	items, err := os.ReadDir(dest)
	if err != nil || len(items) != 0 {
		t.Fatal("partial data in target")
	}
}
