package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHomeMigrationRequiresExplicitReplacementOfOldEnvironment(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	t.Setenv("CYBERAGENT_HOME", filepath.Join(root, "previous custom folder"))
	want := filepath.Join(root, ".universal-code")
	if got := DefaultHome(); got != want {
		t.Fatalf("DefaultHome=%q, want %q", got, want)
	}
	if got, err := PrepareHome(t.Context()); got != "" || err == nil || !strings.Contains(err.Error(), "UNIVERSAL_CODE_HOME") {
		t.Fatalf("retired override did not stop startup: %q, %v", got, err)
	}
	var out, stderr bytes.Buffer
	if code := ExecuteContext(t.Context(), []string{"workspace", "list"}, &out, &stderr); code == 0 || !strings.Contains(stderr.String(), "UNIVERSAL_CODE_HOME") {
		t.Fatalf("CLI ignored migration error: %d %s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "CYBERAGENT_HOME") {
		t.Fatal("CLI displayed a retired variable name")
	}
	if _, err := os.Lstat(want); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("CLI created an empty Home before resolving the conflict")
	}
	custom := filepath.Join(root, "chosen")
	t.Setenv("UNIVERSAL_CODE_HOME", " "+custom+" ")
	if got, err := PrepareHome(t.Context()); got != custom || err != nil {
		t.Fatalf("explicit override did not win: %q, %v", got, err)
	}
}

func TestHomeMigrationDoesNotRunDuringHelpAndVersion(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	t.Setenv("CYBERAGENT_HOME", t.TempDir())
	for _, command := range []string{"help", "version", "__complete"} {
		var out, stderr bytes.Buffer
		if code := ExecuteContext(t.Context(), []string{command}, &out, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("%s failed: %d %s", command, code, stderr.String())
		}
		if command == "version" && out.String() != "Universal-Code "+Version+"\n" {
			t.Errorf("unexpected version: %s", out.String())
		}
		if strings.Contains(strings.ToLower(out.String()), "cyberagent") {
			t.Errorf("retired identity in %s", command)
		}
	}
}
