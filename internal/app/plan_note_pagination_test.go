package app

import (
	"strings"
	"testing"
)

func TestPlanAndNoteListPageMatchingRows(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	created, stderr, code := executeTestCommand(t, "run", "create", "page matching rows", "--profile", "code")
	runID := runIDPattern.FindString(created)
	if code != 0 || runID == "" {
		t.Fatalf("create run: %s %s", created, stderr)
	}
	for _, kind := range []string{"todo", "note"} {
		t.Run(kind, func(t *testing.T) {
			out, err := dispatchForOutput(t, "__complete", kind, "list", "--off")
			if err != nil || out != "--offset\n:4\n" {
				t.Fatalf("offset completion: %q %v", out, err)
			}
			filter := "--owner"
			if kind == "note" {
				filter = "--tag"
			}
			for _, label := range []string{"match", "other", "match"} {
				args := []string{kind, "create", runID, "row", filter, label}
				if kind == "note" {
					args = append(args, "--content", "body")
				}
				if _, stderr, code := executeTestCommand(t, args...); code != 0 {
					t.Fatalf("create %s: %s", kind, stderr)
				}
			}
			list := func(args ...string) string {
				t.Helper()
				cmd := append([]string{kind, "list", runID, filter, "match"}, args...)
				out, stderr, code := executeTestCommand(t, cmd...)
				if code != 0 {
					t.Fatalf("%v: %s", cmd, stderr)
				}
				return strings.TrimSpace(out)
			}
			want := strings.Split(list(), "\n")
			if len(want) != 2 {
				t.Fatalf("expected two filtered rows, got %q", want)
			}
			if got := list("--limit", "1"); got != want[0] {
				t.Fatalf("first page: got %q, want %q", got, want[0])
			}
			if got := list("--offset", "1", "--limit", "1"); got != want[1] {
				t.Fatalf("second page: got %q, want %q", got, want[1])
			}
			if got := list("--offset", "2"); got != map[string]string{"todo": "no plan items", "note": "no notes"}[kind] {
				t.Fatalf("unexpected end-of-results: %s", got)
			}
			for _, offset := range []string{"-1", "100001"} {
				if _, stderr, code := executeTestCommand(t, kind, "list", runID, "--offset", offset); code != 2 || !strings.Contains(stderr, "list offset must be between") {
					t.Fatalf("invalid offset %s: exit=%d stderr=%q", offset, code, stderr)
				}
			}
		})
	}
}
