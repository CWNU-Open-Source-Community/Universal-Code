package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// Exercise the actual paginated entry point with migration aliases enabled only
// for the exclusion check. Every request still reads the workspace afresh.
func TestGlobstarMatcherBoundariesThroughWorkspaceGlob(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"src/target1.go", "src/deep/src/target2.go", "src/deep/generated/target3.go",
		"src/.universal-code/private/target4.go", "src/ignored/target5.go",
		"src/deep/not-a-hit.go",
	} {
		dst := filepath.Join(root, filepath.FromSlash(name))
		mustAgentCodeMkdir(t, filepath.Dir(dst))
		mustAgentCodeWrite(t, dst, "fixture")
	}
	mustAgentCodeWrite(t, filepath.Join(root, ".gitignore"), "ignored/\n")
	// If supported, this matching symlink must not show up as another result.
	out := t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(out, "target6.go"), "other fixture")
	if err := os.Symlink(out, filepath.Join(root, "src", "linked")); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		t.Logf("symlink privilege unavailable; other visibility checks still run: %v", err)
	}
	policy := AgentCodePathPolicy{ExcludePaths: []string{"**/generated/**", "**/.prayu/private/**"}}
	const glob = "**/src/**/target?.go"
	page, err := AgentCodeGlobFiles(root, "matched", glob, "", 1, true, policy)
	if err != nil || !slices.Equal(page.Paths, []string{"src/deep/src/target2.go"}) || page.NextCursor == "" {
		t.Fatalf("first page: %+v, %v", page, err)
	}
	next, err := AgentCodeGlobFiles(root, "matched", glob, page.NextCursor, 1, true, policy)
	if err != nil || !slices.Equal(next.Paths, []string{"src/target1.go"}) || next.NextCursor != "" {
		t.Fatalf("last page: %+v, %v", next, err)
	}
	mustAgentCodeWrite(t, filepath.Join(root, "src", "target9.go"), "new fixture")
	got, err := AgentCodeGlobFiles(root, "matched", glob, "", 10, true, policy)
	want := []string{"src/deep/src/target2.go", "src/target1.go", "src/target9.go"}
	if err != nil || !slices.Equal(got.Paths, want) {
		t.Fatalf("fresh query: %+v, %v; want %v", got, err, want)
	}
}
