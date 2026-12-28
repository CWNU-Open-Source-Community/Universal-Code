package fileedit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProposalShowsOnlyTheChangedEndOfFile(t *testing.T) {
	const path = "notes.txt"
	var contents strings.Builder
	for i := 1; i <= 300; i++ {
		if i > 1 {
			contents.WriteByte('\n')
		}
		fmt.Fprintf(&contents, "row %d", i)
	}
	old := contents.String()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, path), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(newMemoryStore())
	for _, tc := range []struct{ next, oldLast, newLast string }{
		{old + "\n", "-row 300\n\\ No newline at end of file\n", "+row 300\n"},
		{old, "-row 300\n", "+row 300\n\\ No newline at end of file\n"},
	} {
		edit, err := manager.Propose(context.Background(), Proposal{WorkspaceID: "ws", WorkspaceRoot: root, Path: path, ProposedText: tc.next})
		if err != nil {
			t.Fatal(err)
		}
		want := "--- a/notes.txt\n+++ b/notes.txt\n@@ -297,4 +297,4 @@\n row 297\n row 298\n row 299\n" + tc.oldLast + tc.newLast
		if edit.Diff != want {
			t.Fatalf("expected final 4-line approval hunk, got %d lines: %.120q", strings.Count(edit.Diff, "\n"), edit.Diff)
		}
		if _, err := manager.Approve(context.Background(), edit.ID, root); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(after) != tc.next {
			t.Fatalf("applied bytes differ, err=%v", err)
		}
	}
}

func TestUnifiedDiffLineEndingsReplayExactly(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	cases := []struct{ name, before, after string }{
		{"unterminated-both", "old", "new"}, {"add-first-line", "", "one"}, {"empty-file", "one", ""},
		{"unterminated-context", "old\nsame", "new\nsame"},
		{"mixed-crlf-lf", "one\r\ntwo\r\n", "one\r\ntwo\n"},
		{"add-crlf-after-cr", "one\r", "one\r\n"},
		{"blank-final-line", "one\r\n", "one\r\n\r\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "notes.txt")
			if err := os.WriteFile(path, []byte(tc.before), 0600); err != nil {
				t.Fatal(err)
			}
			diff := UnifiedDiff("notes.txt", tc.before, tc.after)
			cmd := exec.Command(git, "-c", "apply.whitespace=nowarn", "apply", "--no-index", "-")
			cmd.Dir = root
			cmd.Stdin = strings.NewReader(diff)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git apply: %s: %v\n%q", out, err, diff)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != tc.after {
				t.Fatalf("diff replay produced %q, want %q: %v", after, tc.after, err)
			}
		})
	}
}
