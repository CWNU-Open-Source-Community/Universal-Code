package identitymigration

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestStorageRejectsOverlappingWindowsAliases(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "Long Storage Parent")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	long, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	p, err := windows.UTF16PtrFromString(parent)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		t.Fatalf("short path: length=%d err=%v", n, err)
	}
	short := windows.UTF16ToString(buf[:n])
	if strings.EqualFold(long, short) {
		t.Skip("volume does not provide 8.3 aliases")
	}
	// Neither chosen subdirectory needs to exist during installer preflight.
	data := filepath.Join(long, "Data")
	if !SameFolder(data, filepath.Join(short, "data")) || SameFolder(data, filepath.Join(short, "Data2")) {
		t.Fatal("storage comparison confused an alias and a sibling")
	}
	for _, work := range []string{short, filepath.Join(short, "Data"), filepath.Join(short, "data", "Chats")} {
		if err := SeparateFolders(data, work); !errors.Is(err, ErrLocationOverlap) {
			t.Errorf("allowed overlapping folders %q, %q: %v", data, work, err)
		}
	}
	if err := SeparateFolders(data, filepath.Join(short, "Data2")); err != nil {
		t.Fatal("rejected sibling", err)
	}
}
