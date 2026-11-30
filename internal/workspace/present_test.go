package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPresentRejectsHiddenExcludedMissingAndNonRegularFiles(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"notes.md", ".private", "ignored.txt", "excluded.md", ".gitignore"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte("ignored.txt\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	policy := AgentCodePathPolicy{ExcludePaths: []string{"excluded.md"}}
	for _, p := range []string{".private", "ignored.txt", "excluded.md", "../outside", "missing.txt", "folder"} {
		if err := ValidateDeliverables(root, []string{"notes.md", p}, policy); err == nil {
			t.Errorf("unexpectedly delivered %q", p)
		}
	}
}
