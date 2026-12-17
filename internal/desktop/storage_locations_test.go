package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestDesktopStorageLocationsKeepNativeAuthority(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	root := t.TempDir()
	home := homepath.Default(root)
	db, err := store.Open(filepath.Join(home, homepath.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &ControlPlane{stateStore: db}
	b := newWorkspaceImportBridge(t, testWorkspaceDirectoryPicker{}, c)
	selected := ""
	opened := ""
	b.storage = c.StorageSettings(identitymigration.Profile{Home: home, UserRoot: root, InstallDir: filepath.Join(root, "binary")}, func(context.Context, string) (string, error) { return selected, nil }, func(folder string) error { opened = folder; return nil }, false)
	if _, err := b.GetStorageLocations(); err == nil {
		t.Fatal("storage exposed without workspace feature")
	}
	b.bootstrap.ProjectlessWorkspacesEnabled = true
	if choice, err := b.ChooseApplicationDirectory(); err != nil || choice.Status != "cancelled" {
		t.Fatal(choice, err)
	}
	if b.ScheduleDataMigration(t.TempDir()) == nil || b.OpenStorageDirectory(t.TempDir()) == nil || opened != "" {
		t.Fatal("accepted a renderer path")
	}
	if b.OpenStorageDirectory("data") != nil || opened != home {
		t.Fatal("did not open selected profile")
	}
	selected = filepath.Join(root, "binary")
	if _, err := b.ChooseApplicationDirectory(); err == nil {
		t.Fatal("installation folder accepted")
	}
	selected = t.TempDir()
	choice, err := b.ChooseApplicationDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if b.ScheduleDataMigration(selected) == nil {
		t.Fatal("raw path accepted as handle")
	}
	if err = b.ScheduleDataMigration(choice.Selection.Handle); err != nil {
		t.Fatal(err)
	}
	if b.ScheduleDataMigration(choice.Selection.Handle) == nil {
		t.Fatal("used handle accepted")
	}
	info, err := b.GetStorageLocations()
	if err != nil || info.Pending != selected || info.Directory != home {
		t.Fatal("wrong pending state", info, err)
	}
	if _, err := b.ChooseProjectlessDirectory(); err == nil {
		t.Fatal("new workspace could overlap pending data")
	}
	if err := b.CancelDataMigration(); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(selected)
	if err != nil {
		t.Fatal(err)
	}
	work, err := b.ChooseProjectlessDirectory()
	if err != nil || work.Status != "selected" || work.Settings == nil || work.Settings.DirectoryPath != want {
		t.Fatalf("select workspace %q: settings=%+v err=%v, want %q", selected, work.Settings, err, want)
	}
	opened = ""
	if err := b.OpenStorageDirectory("workspace"); err != nil || opened != want {
		t.Fatalf("open workspace: got %q, want %q, err=%v", opened, want, err)
	}
	if choice, err := b.GetStorageLocations(); err != nil || choice.Pending != "" {
		t.Fatal("move not cancelled")
	}
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	if info, err = b.GetStorageLocations(); err != nil || !info.Managed {
		t.Fatal(info, err)
	}
	if _, err = b.ChooseApplicationDirectory(); err == nil {
		t.Fatal("managed app allowed change")
	}
	if _, err = os.Stat(filepath.Join(selected, homepath.DatabaseName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("live app moved the database")
	}
}
