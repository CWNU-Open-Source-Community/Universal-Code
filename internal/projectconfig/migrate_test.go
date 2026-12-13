package projectconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateDirectoryPreservesNarrowingAndInstructions(t *testing.T) {
	root := t.TempDir()
	writeConfig(t, root, "protocol: project_config.v1\nread_only: true\n")
	if err := os.WriteFile(filepath.Join(root, ConfigDirName, "instructions.md"), []byte("Keep private files out of commits."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, ConfigDirName), filepath.Join(root, previousConfigDir)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadWorkspace(t.Context(), root); err == nil || !strings.Contains(err.Error(), "project-config migrate") {
		t.Fatalf("old restrictions silently ignored: %v", err)
	}
	if _, err := DiscoverInstructions(t.Context(), root, "."); err == nil {
		t.Fatal("old instructions silently ignored")
	}
	if moved, err := MigrateDirectory(t.Context(), root); err != nil || !moved {
		t.Fatalf("migrate: %t %v", moved, err)
	}
	c, found, err := LoadWorkspace(t.Context(), root)
	if err != nil || !found || c.ReadOnly == nil || !*c.ReadOnly {
		t.Fatalf("lost restriction: %v", err)
	}
	if got, err := DiscoverInstructions(t.Context(), root, "."); err != nil || len(got.Sources) != 1 {
		t.Fatalf("lost instructions: %v", err)
	}
	if moved, err := MigrateDirectory(t.Context(), root); moved || err != nil {
		t.Fatalf("repeat: %t %v", moved, err)
	}
}
func TestMigrateDirectoryRejectsConflictsAndLinks(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, previousConfigDir)
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, root, "protocol: project_config.v1\n")
	if moved, err := MigrateDirectory(t.Context(), root); moved || err == nil {
		t.Fatal("merged conflicting settings")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(old, filepath.Join(elsewhere, previousConfigDir)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if moved, err := MigrateDirectory(t.Context(), elsewhere); moved || err == nil {
		t.Fatal("accepted symlink")
	}
}
