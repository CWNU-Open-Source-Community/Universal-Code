package repository

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestThreadGitMetadataListsCompleteLongBranchNames(t *testing.T) {
	root := newMutationRepo(t)
	exe, err := NewMutationExecutor()
	if err != nil {
		t.Fatal(err)
	}
	const count = 600
	git := func(args ...string) string { return fixtureGit(t, append([]string{"-C", root}, args...)...) }
	// The temporary directory plus a loose ref and its lock can exceed
	// MAX_PATH before the fixture packs the refs on Windows.
	git("config", "core.longpaths", "true")
	head, current := git("rev-parse", "HEAD"), git("branch", "--show-current")
	names := []string{current, "refs/heads/literal"}
	var lines strings.Builder
	fmt.Fprintf(&lines, "create refs/heads/refs/heads/literal %s\n", head)
	for i := range count {
		branch := fmt.Sprintf("v%03d-%s", i, strings.Repeat("n", 190))
		fmt.Fprintf(&lines, "create refs/heads/%s %s\n", branch, head)
		names = append(names, branch)
	}
	update := exec.Command("git", "-C", root, "update-ref", "--stdin")
	update.Stdin = strings.NewReader(lines.String())
	if output, err := update.CombinedOutput(); err != nil {
		t.Fatalf("create branches: %s %v", output, err)
	}
	git("tag", names[len(names)-1])
	git("pack-refs", "--all")
	got, err := exe.ReadThreadGitBranches(t.Context(), root)
	slices.Sort(names)
	if err != nil || !slices.Equal(got, names) {
		t.Fatalf("metadata returned %d branches, wanted all %d exact names: %v", len(got), len(names), err)
	}
}
