package repository

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
)

// Use a real depth-limited clone: the shallow object's raw parent ID is
// intact, but its parent object is not available locally.
func TestHistoryAtShallowBoundary(t *testing.T) {
	origin := newMutationRepo(t)
	for _, s := range []string{"boundary", "tip"} {
		if err := os.WriteFile(filepath.Join(origin, "base.txt"), []byte(s+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, "-C", origin, "commit", "-qam", s)
	}
	for _, depth := range []string{"1", "2"} {
		t.Run("depth"+depth, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "clone")
			fixtureGit(t, "clone", "--no-local", "--quiet", "--depth="+depth, origin, dst)
			h, err := InspectHistory(t.Context(), dst, "workspace-1")
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if depth == "2" {
				want = 2
			}
			if !h.Truncated || h.ReturnedCommitCount != want || len(h.Commits) != want || h.Commits[0].Subject != "tip" || h.Commits[want-1].ParentCount != 1 {
				t.Fatalf("wrong available history: %+v", h)
			}
			if depth == "2" && h.Commits[1].Subject != "boundary" {
				t.Fatalf("missing boundary: %+v", h.Commits)
			}
			fh, err := InspectFileHistory(t.Context(), dst, "workspace-1", "base.txt")
			if err != nil {
				t.Fatal(err)
			}
			if !fh.Truncated || fh.ScannedCommitCount != want || fh.ReturnedEntryCount != want-1 || len(fh.Entries) != want-1 || fh.Observed != (want > 1) {
				t.Fatalf("wrong file history: %+v", fh)
			}
			if depth == "2" && (fh.Entries[0].Subject != "tip" || fh.Entries[0].Change != "modified") {
				t.Fatalf("wrong known change: %+v", fh.Entries)
			}
			// With no declared boundary this is a broken repository, not a shorter history.
			if err := os.Remove(filepath.Join(dst, ".git", "shallow")); err != nil {
				t.Fatal(err)
			}
			if _, err := InspectHistory(t.Context(), dst, "workspace-1"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
				t.Fatalf("history swallowed missing parent: %v", err)
			}
			if _, err := InspectFileHistory(t.Context(), dst, "workspace-1", "base.txt"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
				t.Fatalf("file history swallowed missing parent: %v", err)
			}
		})
	}
}

// Git can still have the parent stored for a different ref; its presence does
// not make that parent reachable through a declared shallow boundary.
func TestHistoryHonorsShallowMarkerEvenWhenParentIsPresent(t *testing.T) {
	root := newMutationRepo(t)
	fixtureGit(t, "-C", root, "commit", "--allow-empty", "-m", "shallow tip")
	id := fixtureGit(t, "-C", root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, ".git", "shallow"), []byte(id+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	history, err := InspectHistory(t.Context(), root, "workspace-1")
	if err != nil || !history.Truncated || len(history.Commits) != 1 || history.Commits[0].ObjectID != id {
		t.Fatalf("explicit boundary not honored: %+v, %v", history, err)
	}
	files, err := InspectFileHistory(t.Context(), root, "workspace-1", "base.txt")
	if err != nil || !files.Truncated || files.ScannedCommitCount != 1 || len(files.Entries) != 0 {
		t.Fatalf("fabricated boundary change: %+v, %v", files, err)
	}
	// A missing parent is expected at a boundary; a missing local tree is not.
	tree := fixtureGit(t, "-C", root, "rev-parse", "HEAD^{tree}")
	if err := os.Remove(filepath.Join(root, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectFileHistory(t.Context(), root, "workspace-1", "base.txt"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("file history masked an unreadable boundary tree: %v", err)
	}
}

func TestHistoryRejectsMalformedShallowMetadata(t *testing.T) {
	root := newMutationRepo(t)
	if err := os.WriteFile(filepath.Join(root, ".git", "shallow"), []byte("unparseable\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectHistory(t.Context(), root, "workspace-1"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("history ignored invalid metadata: %v", err)
	}
	if _, err := InspectFileHistory(t.Context(), root, "workspace-1", "base.txt"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("file history ignored invalid metadata: %v", err)
	}
}
