//go:build windows && amd64

package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sandboxtest"
	"golang.org/x/sys/windows"
)

func localUpgradeRoots(t *testing.T) (string, string) {
	t.Helper()
	base, err := sandboxtest.CanonicalRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", base)
	current := filepath.Join(base, "UniversalCode", localOwnerDirectoryName)
	if resolved, err := resolveLocalOwnerRoot(""); err != nil || resolved != current {
		t.Fatal("default owner root is not isolated in the test directory")
	}
	return current, filepath.Join(base, "TraverseBoard", localOwnerDirectoryName)
}

func requireLocalUpgradeBlocked(t *testing.T) {
	t.Helper()
	backend, err := NewPlatformLocalBackend()
	if backend != nil {
		_ = backend.Close()
		t.Fatal("opened a backend with unresolved previous ownership")
	}
	if !errors.Is(err, ErrLocalSandboxUnavailable) || !strings.Contains(err.Error(), "previous version") ||
		strings.Contains(err.Error(), os.Getenv("APPDATA")) {
		t.Fatalf("expected path-free recovery guidance, got %v", err)
	}
}

func TestWindowsLocalOwnerUpgradeDoesNotCreateOldState(t *testing.T) {
	current, previous := localUpgradeRoots(t)
	for _, empty := range []bool{false, true} {
		if empty {
			if err := os.MkdirAll(previous, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		backend, err := NewPlatformLocalBackend()
		if err != nil {
			t.Fatal(err)
		}
		b := backend.(*windowsLocalBackend)
		if err := backend.Close(); err != nil {
			t.Fatal(err)
		}
		if b.ownerRoot != current || b.initErr != nil {
			t.Fatalf("new owner root not initialized: %v", b.initErr)
		}
		if _, err := os.Lstat(filepath.Join(previous, localOwnerLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("created an old lock during upgrade")
		}
	}
}

func TestWindowsLocalOwnerUpgradeSerializesWithPreviousRuntime(t *testing.T) {
	_, previous := localUpgradeRoots(t)
	if err := os.MkdirAll(previous, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(previous, localOwnerLockName)
	old, err := acquireLocalOwnerLock(path)
	if err != nil {
		t.Fatal(err)
	}
	requireLocalUpgradeBlocked(t)
	if err := windows.CloseHandle(old); err != nil {
		t.Fatal(err)
	}
	backend, err := NewPlatformLocalBackend()
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	if other, err := acquireLocalOwnerLock(path); err == nil {
		_ = windows.CloseHandle(other)
		t.Fatal("previous runtime could start during new owner recovery")
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	released, err := acquireLocalOwnerLock(path)
	if err != nil {
		t.Fatal("previous lock was not released:", err)
	}
	if err := windows.CloseHandle(released); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsLocalOwnerUpgradePreservesInterruptedJournals(t *testing.T) {
	for _, name := range []string{strings.Repeat("a", 64) + ".json", "owner.json.tmp", "scratch-incomplete"} {
		t.Run(name, func(t *testing.T) {
			current, previous := localUpgradeRoots(t)
			for _, root := range []string{current, previous} {
				if err := os.MkdirAll(root, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if name != "owner.json.tmp" {
				if err := os.WriteFile(filepath.Join(previous, localOwnerLockName), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			oldEvidence := filepath.Join(previous, name)
			if strings.HasPrefix(name, localScratchPrefix) {
				if err := os.Mkdir(oldEvidence, 0o700); err != nil {
					t.Fatal(err)
				}
				oldEvidence = filepath.Join(oldEvidence, "state")
			}
			files := []string{oldEvidence, filepath.Join(current, "current.json.tmp")}
			for _, path := range files {
				if err := os.WriteFile(path, []byte("preserve"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			requireLocalUpgradeBlocked(t)
			for _, path := range files {
				if data, err := os.ReadFile(path); err != nil || string(data) != "preserve" {
					t.Fatalf("journal changed before recovery: %v", err)
				}
			}
			portable, err := NewPlatformLocalBackend(WithLocalOwnerRoot(filepath.Join(t.TempDir(), "portable")))
			if err != nil {
				t.Fatal("explicit owner root consulted the default directory:", err)
			}
			if err := portable.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
	if validLocalProfileName("TraverseBoard.Local." + strings.Repeat("a", 32)) {
		t.Fatal("previous profiles must not grant current cleanup authority")
	}
}

func TestWindowsLocalOwnerUpgradeRejectsLinkedLock(t *testing.T) {
	_, previous := localUpgradeRoots(t)
	if err := os.MkdirAll(previous, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(previous), "other")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, filepath.Join(previous, localOwnerLockName)); err != nil {
		t.Fatal(err)
	}
	requireLocalUpgradeBlocked(t)
}
