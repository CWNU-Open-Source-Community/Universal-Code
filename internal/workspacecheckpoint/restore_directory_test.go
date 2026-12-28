package workspacecheckpoint

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRestoreRefusesDirectoryBeforeChangingOtherFilesOrIndex(t *testing.T) {
	for _, tc := range []struct {
		name, dir string
		empty     bool
		kind      ConflictKind
	}{
		{"populated", "z", false, ConflictUnrecoverable},
		{"empty", "z", true, ConflictUnrecoverable},
		{"case-aliased-directory", "Z", true, ConflictRedirectedPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newCheckpointRepository(t)
			now := time.Now().UTC()
			first := filepath.Join(root, "a.txt") // processed before z in path order
			dst := filepath.Join(root, "z")
			mustCheckpointWrite(t, first, []byte("before"))
			mustCheckpointWrite(t, dst, []byte("file"))
			runCheckpointGit(t, root, "add", "-A")
			target := captureRestoreFixture(t, root, "target", "target-receipt", now)
			mustCheckpointWrite(t, first, []byte("after"))
			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
			dst = filepath.Join(root, tc.dir)
			if err := os.Mkdir(dst, 0o755); err != nil {
				t.Fatal(err)
			}
			nested := filepath.Join(dst, "nested.txt")
			if !tc.empty {
				mustCheckpointWrite(t, nested, []byte("nested"))
			}
			runCheckpointGit(t, root, "add", "-A")
			current := captureRestoreFixture(t, root, "current", "current-receipt", now.Add(time.Second))
			indexPath := filepath.Join(root, ".git", "index")
			index, err := os.ReadFile(indexPath)
			if err != nil {
				t.Fatal(err)
			}
			conflictsAtDestination := func(p Preview) bool {
				return p.RecoveryLevel == RecoveryUnavailable && slices.ContainsFunc(p.Conflicts, func(c Conflict) bool {
					return c.Kind == tc.kind && c.Path == "z"
				})
			}
			for _, preview := range []func() (Preview, error){
				func() (Preview, error) { return PreviewLiveRestore(t.Context(), root, current, target, current) },
				func() (Preview, error) {
					return PreviewLiveWorkspaceRestore(t.Context(), root, current, target, current)
				},
			} {
				if p, err := preview(); err != nil || !conflictsAtDestination(p) {
					t.Fatalf("directory not reported before restore: %+v, %v", p, err)
				}
			}
			result, err := ApplyRestore(t.Context(), root, current, target, current)
			var conflict *ConflictError
			if !errors.As(err, &conflict) || !conflictsAtDestination(result.Preview) ||
				len(result.AppliedPaths)+len(result.DeletedPaths) != 0 || result.IndexRestored {
				t.Fatalf("directory not rejected before writes: %+v, %v", result, err)
			}
			if data, err := os.ReadFile(first); err != nil || string(data) != "after" {
				t.Fatalf("earlier file changed: %q, %v", data, err)
			}
			if info, err := os.Stat(dst); err != nil || !info.IsDir() {
				t.Fatalf("directory changed: %v, %v", info, err)
			}
			if !tc.empty {
				if data, err := os.ReadFile(nested); err != nil || string(data) != "nested" {
					t.Fatalf("child changed: %q, %v", data, err)
				}
			}
			if data, err := os.ReadFile(indexPath); err != nil || !bytes.Equal(data, index) {
				t.Fatalf("Git index changed, read error: %v", err)
			}
		})
	}
}

func TestRestoreCanReplaceFileWithDirectoryOfFiles(t *testing.T) {
	root := newCheckpointRepository(t)
	now := time.Now().UTC()
	dst := filepath.Join(root, "entry")
	nested := filepath.Join(dst, "nested.txt")
	mustCheckpointWrite(t, nested, []byte("original child"))
	runCheckpointGit(t, root, "add", "-A")
	target := captureRestoreFixture(t, root, "target", "target-receipt", now)
	for _, path := range []string{nested, dst} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	mustCheckpointWrite(t, dst, []byte("replacement"))
	runCheckpointGit(t, root, "add", "-A")
	current := captureRestoreFixture(t, root, "current", "current-receipt", now.Add(time.Second))
	p, err := PreviewLiveRestore(t.Context(), root, current, target, current)
	if err != nil || len(p.Conflicts) != 0 {
		t.Fatalf("valid reverse transition blocked: %+v %v", p, err)
	}
	if _, err := ApplyRestore(t.Context(), root, current, target, current); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(nested); err != nil || string(data) != "original child" {
		t.Fatalf("child not restored: %q, %v", data, err)
	}
}

// Empty directories are absent from Git's inventory even when they replace a
// file after the current checkpoint. Check the source of a folded rename too.
func TestRestoreKeepsDirectoryAtAlreadyDeletedOrRenamedSource(t *testing.T) {
	for _, rename := range []bool{false, true} {
		t.Run(map[bool]string{false: "delete", true: "rename"}[rename], func(t *testing.T) {
			root := newCheckpointRepository(t)
			now := time.Now().UTC()
			earlier, source, dest := filepath.Join(root, "a.txt"), filepath.Join(root, "z"), filepath.Join(root, "b")
			mustCheckpointWrite(t, earlier, []byte("before"))
			if rename {
				mustCheckpointWrite(t, dest, []byte("move"))
			}
			target := captureRestoreFixture(t, root, "target", "receipt-target", now)
			mustCheckpointWrite(t, earlier, []byte("after"))
			if rename {
				if err := os.Rename(dest, source); err != nil {
					t.Fatal(err)
				}
			} else {
				mustCheckpointWrite(t, source, []byte("remove"))
			}
			current := captureRestoreFixture(t, root, "current", "receipt-current", now.Add(time.Second))
			if err := os.Remove(source); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(source, 0o755); err != nil {
				t.Fatal(err)
			}
			observed := captureRestoreFixture(t, root, "observed", "receipt-observed", now.Add(2*time.Second))
			p, err := PreviewLiveRestore(t.Context(), root, current, target, observed)
			if err != nil || len(p.Conflicts) != 0 {
				t.Fatalf("already absent file must not block restore: %+v %v", p, err)
			}
			result, err := ApplyRestore(t.Context(), root, current, target, observed)
			if err != nil || len(result.DeletedPaths) != 0 {
				t.Fatalf("source directory was not preserved: %+v %v", result, err)
			}
			if data, err := os.ReadFile(earlier); err != nil || string(data) != "before" {
				t.Fatalf("earlier file was not restored: %q %v", data, err)
			}
			if info, err := os.Stat(source); err != nil || !info.IsDir() {
				t.Fatalf("unrelated directory was not preserved: %v %v", info, err)
			}
			if rename {
				if data, err := os.ReadFile(dest); err != nil || string(data) != "move" {
					t.Fatalf("rename destination not restored: %q %v", data, err)
				}
			} else if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected destination: %v", err)
			}
		})
	}
}

func TestRestoreKeepsOrderedCaseOnlyFileRename(t *testing.T) {
	root := newCheckpointRepository(t)
	now := time.Now().UTC()
	old, newPath := filepath.Join(root, "z.md"), filepath.Join(root, "Z.md")
	mustCheckpointWrite(t, old, []byte("keep"))
	if _, err := os.Stat(newPath); err == nil {
		t.Skip("requires a case-sensitive filesystem")
	}
	runCheckpointGit(t, root, "add", "-A")
	target := captureRestoreFixture(t, root, "target", "target-receipt", now)
	if err := os.Rename(old, newPath); err != nil {
		t.Fatal(err)
	}
	runCheckpointGit(t, root, "add", "-A")
	current := captureRestoreFixture(t, root, "current", "current-receipt", now.Add(time.Second))
	if current.Checkpoint.RecoveryLevel != RecoveryComplete {
		t.Skip("Git did not record a recoverable case-only rename on this filesystem")
	}
	p, err := PreviewLiveRestore(t.Context(), root, current, target, current)
	if err != nil || len(p.Conflicts) != 0 {
		t.Fatalf("regular rename blocked: %+v, %v", p, err)
	}
	result, err := ApplyRestore(t.Context(), root, current, target, current)
	if err != nil || !slices.Contains(result.DeletedPaths, "Z.md") || !slices.Contains(result.AppliedPaths, "z.md") {
		t.Fatalf("regular rename not restored: %+v, %v", result, err)
	}
}

func TestRestoreChecksPathsCreatedByEarlierWrites(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		keepDirs, reject    bool
	}{
		{"missing aliases", "Docs/a", "docs/b", false, true},
		{"nested Unicode aliases", "shared/Σ/a", "shared/ς/b", false, true},
		{"same planned parent", "Docs/a", "Docs/b", false, false},
		{"existing exact parents", "Docs/a", "docs/b", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newCheckpointRepository(t)
			first := filepath.Join(root, filepath.FromSlash(tc.first))
			second := filepath.Join(root, filepath.FromSlash(tc.second))
			mustCheckpointWrite(t, first, []byte("one"))
			if !strings.HasPrefix(tc.second, filepath.ToSlash(filepath.Dir(tc.first))+"/") {
				if _, err := os.Stat(filepath.Dir(second)); err == nil {
					t.Skip("requires independently addressable directories")
				}
			}
			mustCheckpointWrite(t, second, []byte("two"))
			early := filepath.Join(root, "0-earlier")
			mustCheckpointWrite(t, early, []byte("target"))
			runCheckpointGit(t, root, "add", "-A")
			now := time.Now().UTC()
			target := captureRestoreFixture(t, root, "target", "target-receipt", now)
			for _, f := range []string{first, second} {
				if err := os.Remove(f); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.keepDirs {
				for _, d := range []string{filepath.Dir(first), filepath.Dir(second)} {
					if err := os.Remove(d); err != nil && !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
				}
			}
			mustCheckpointWrite(t, early, []byte("current"))
			runCheckpointGit(t, root, "add", "-A")
			current := captureRestoreFixture(t, root, "current", "current-receipt", now.Add(time.Second))
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			index := filepath.Join(root, ".git", "index")
			before := read(index)
			p, err := PreviewLiveRestore(t.Context(), root, current, target, current)
			if err != nil {
				t.Fatal(err)
			}
			result, err := ApplyRestore(t.Context(), root, current, target, current)
			if tc.reject {
				var conflict *ConflictError
				if p.RecoveryLevel != RecoveryUnavailable || !slices.ContainsFunc(p.Conflicts, func(c Conflict) bool {
					return c.Kind == ConflictRedirectedPath && (c.Path == tc.first || c.Path == tc.second)
				}) ||
					!errors.As(err, &conflict) || len(result.AppliedPaths)+len(result.DeletedPaths) != 0 || result.IndexRestored || !bytes.Equal(before, read(index)) || string(read(early)) != "current" {
					t.Fatalf("not rejected before writes: preview=%+v, result=%+v, err=%v", p, result, err)
				}
			} else if len(p.Conflicts) != 0 || err != nil || string(read(first)) != "one" || string(read(second)) != "two" {
				t.Fatalf("valid restore blocked: %+v %v", p, err)
			}
		})
	}
}

func TestRestoreChecksPlannedWritesBeforeAlreadyAbsentRemovals(t *testing.T) {
	for _, tc := range []struct {
		name, source, dest, extra string
		reject                    bool
	}{
		{"written alias before removal", "z.md", "Z.md", "", true},
		{"file blocks removal of child", "z/child", "z", "", true},
		{"separate write after folded rename destination", "z.md", "A.md", "Z.md", true},
		{"absent source before case-only destination", "Z.md", "z.md", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newCheckpointRepository(t)
			now := time.Now().UTC()
			early := filepath.Join(root, "0-first")
			dst := filepath.Join(root, tc.dest)
			src := filepath.Join(root, filepath.FromSlash(tc.source))
			mustCheckpointWrite(t, early, []byte("target"))
			mustCheckpointWrite(t, dst, []byte("moved"))
			if tc.extra != "" {
				mustCheckpointWrite(t, filepath.Join(root, tc.extra), []byte("independent"))
			}
			if strings.EqualFold(tc.source, tc.dest) || strings.EqualFold(tc.source, tc.extra) {
				if _, err := os.Stat(src); err == nil {
					t.Skip("requires a case-sensitive filesystem")
				}
			}
			runCheckpointGit(t, root, "add", "-A")
			target := captureRestoreFixture(t, root, "target", "receipt-target", now)
			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
			if tc.extra != "" {
				if err := os.Remove(filepath.Join(root, tc.extra)); err != nil {
					t.Fatal(err)
				}
			}
			mustCheckpointWrite(t, early, []byte("current"))
			mustCheckpointWrite(t, src, []byte("moved"))
			runCheckpointGit(t, root, "add", "-A")
			current := captureRestoreFixture(t, root, "current", "receipt-current", now.Add(time.Second))
			if err := os.Remove(src); err != nil {
				t.Fatal(err)
			}
			if dir := filepath.Dir(src); dir != root {
				if err := os.Remove(dir); err != nil {
					t.Fatal(err)
				}
			}
			observed := captureRestoreFixture(t, root, "observed", "receipt-observed", now.Add(2*time.Second))
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			index := filepath.Join(root, ".git", "index")
			before := read(index)
			p, err := PreviewLiveRestore(t.Context(), root, current, target, observed)
			if err != nil {
				t.Fatal(err)
			}
			r, err := ApplyRestore(t.Context(), root, current, target, observed)
			if !tc.reject {
				if len(p.Conflicts) != 0 || err != nil || string(read(dst)) != "moved" || string(read(early)) != "target" || !r.IndexRestored {
					t.Fatalf("valid restore blocked: preview=%+v, result=%+v, err=%v", p, r, err)
				}
				return
			}
			var conflict *ConflictError
			if !slices.ContainsFunc(p.Conflicts, func(c Conflict) bool { return c.Path == tc.source && c.Kind == ConflictRedirectedPath }) ||
				p.RecoveryLevel != RecoveryUnavailable || !errors.As(err, &conflict) || len(r.AppliedPaths)+len(r.DeletedPaths) != 0 || r.IndexRestored ||
				!bytes.Equal(read(index), before) || string(read(early)) != "current" {
				t.Fatalf("not rejected before writes: preview=%+v, result=%+v, err=%v", p, r, err)
			}
			for _, target := range []string{tc.dest, tc.extra} {
				if target == "" {
					continue
				}
				if _, err := os.Lstat(filepath.Join(root, target)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected destination %s: %v", target, err)
				}
			}
		})
	}
}
