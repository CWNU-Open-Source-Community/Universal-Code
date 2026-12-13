package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
)

func TestAgentIgnorePreservesSignificantWhitespace(t *testing.T) {
	root := t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(root, ".gitignore"),
		"notes\\ \r\n  draft.txt\nreport.txt   \n")
	rules := loadAgentIgnoreRules(root)
	for _, test := range []struct {
		index   int
		match   string
		noMatch string
	}{
		{0, "notes ", "notes"},
		{1, "  draft.txt", "draft.txt"},
		{2, "report.txt", "report.txt "},
	} {
		if test.index >= len(rules) || !agentIgnoreMatches(rules[test.index], test.match, false) ||
			agentIgnoreMatches(rules[test.index], test.noMatch, false) {
			t.Fatalf("ignore rule %d did not preserve the spelling of %q", test.index, test.match)
		}
	}
}

func TestAgentCodeReadListGlobAndGrepAreBoundedAndStable(t *testing.T) {
	root := t.TempDir()
	mustAgentCodeMkdir(t, filepath.Join(root, "src", "nested"))
	mustAgentCodeWrite(t, filepath.Join(root, ".gitignore"), "ignored.txt\n")
	mustAgentCodeWrite(t, filepath.Join(root, "ignored.txt"), "do not expose\n")
	mustAgentCodeWrite(t, filepath.Join(root, ".secret"), "do not expose\n")
	mustAgentCodeMkdir(t, filepath.Join(root, ".github", "workflows"))
	mustAgentCodeWrite(t, filepath.Join(root, ".github", "workflows", "ci.yml"), "name: ci\n")
	content := "alpha\r\nbeta alpha\r\ngamma\r\n"
	mustAgentCodeWrite(t, filepath.Join(root, "src", "nested", "main.go"), content)
	mustAgentCodeWrite(t, filepath.Join(root, "src", "other.go"), "alpha\n")

	first, err := AgentCodeListDirectory(root, "workspace-1", "src", "", 1, false)
	if err != nil || len(first.Items) != 1 || !first.Truncated || first.NextCursor == "" {
		t.Fatalf("first list page=%#v err=%v", first, err)
	}
	second, err := AgentCodeListDirectory(root, "workspace-1", "src", first.NextCursor, 1, false)
	if err != nil || len(second.Items) != 1 || second.Items[0].Path <= first.Items[0].Path {
		t.Fatalf("second list page=%#v err=%v", second, err)
	}
	if _, err := AgentCodeListDirectory(root, "workspace-2", "src", first.NextCursor, 1,
		false); err == nil || apperror.CodeOf(apperror.Normalize(err)) != apperror.CodeConflict {
		t.Fatalf("cursor crossed Workspace identity: %v", err)
	}
	rootList, err := AgentCodeListDirectory(root, "workspace-1", ".", "", 20, false)
	if err != nil {
		t.Fatal(err)
	}
	foundGitHub := false
	for _, item := range rootList.Items {
		if item.Path == "ignored.txt" || item.Path == ".secret" || item.Path == ".git" {
			t.Fatalf("hidden or ignored entry leaked: %#v", rootList.Items)
		}
		foundGitHub = foundGitHub || item.Path == ".github"
	}
	if !foundGitHub {
		t.Fatalf("Go-allowlisted .github evidence was not listed: %#v", rootList.Items)
	}

	read, err := AgentCodeReadFile(root, "workspace-1", "src/nested/main.go", 2, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	if read.Content != "beta alpha" || read.Encoding != "utf-8" || read.Newline != "crlf" ||
		read.ContentSHA256 != hex.EncodeToString(sum[:]) || !read.Truncated || read.TotalLines != 3 {
		t.Fatalf("unexpected bounded read: %#v", read)
	}

	glob, err := AgentCodeGlobFiles(root, "workspace-1", "src/**/*.go", "", 20, false)
	if err != nil || len(glob.Paths) != 2 || glob.Paths[0] != "src/nested/main.go" ||
		glob.Paths[1] != "src/other.go" {
		t.Fatalf("recursive glob=%#v err=%v", glob, err)
	}
	grep1, err := AgentCodeGrepFiles(root, "workspace-1", "alpha", "**/*.go", "", 1,
		true, false)
	if err != nil || len(grep1.Matches) != 1 || grep1.NextCursor == "" || !grep1.Truncated {
		t.Fatalf("first grep page=%#v err=%v", grep1, err)
	}
	grep2, err := AgentCodeGrepFiles(root, "workspace-1", "alpha", "**/*.go",
		grep1.NextCursor, 10, true, false)
	if err != nil || len(grep2.Matches) != 2 ||
		grep2.Matches[0].Path+string(rune(grep2.Matches[0].Line)) ==
			grep1.Matches[0].Path+string(rune(grep1.Matches[0].Line)) {
		t.Fatalf("second grep page=%#v err=%v", grep2, err)
	}
}

func TestAgentCodeSearchPreservesLiteralPathWhitespace(t *testing.T) {
	root := t.TempDir()
	const spaced = " notes.txt "
	exact, err := rootfs.ExactAbsolutePath(filepath.Join(root, spaced))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(exact); err != nil && !os.IsNotExist(err) {
			t.Error(err)
		}
	})
	mustAgentCodeWrite(t, filepath.Join(root, " notes.txt"), "needle neighbor\n")
	mustAgentCodeWrite(t, exact, "needle exact\n")
	list, err := AgentCodeListDirectory(root, "ws", ".", "", 10, false)
	if err != nil || len(list.Items) != 2 || list.Items[1].Path != spaced {
		t.Fatalf("directory listing lost the exact path: %#v, %v", list.Items, err)
	}
	glob, err := AgentCodeGlobFiles(root, "ws", spaced, "", 10, false)
	if err != nil || len(glob.Paths) != 1 || glob.Paths[0] != spaced || glob.Pattern != spaced {
		t.Errorf("literal glob did not select the exact file: %#v, %v", glob, err)
	}
	grep, err := AgentCodeGrepFiles(root, "ws", "needle", spaced, "", 10, true, false)
	if err != nil || len(grep.Matches) != 1 || grep.Matches[0].Path != spaced ||
		grep.Matches[0].Snippet != "needle exact" {
		t.Errorf("literal grep did not read the exact file: %#v, %v", grep, err)
	}
}

func TestAgentCodePathsFailClosed(t *testing.T) {
	root := t.TempDir()
	mustAgentCodeMkdir(t, filepath.Join(root, "src"))
	mustAgentCodeWrite(t, filepath.Join(root, "src", "Case.txt"), "text")
	mustAgentCodeWrite(t, filepath.Join(root, ".gitignore"), "generated/\n")
	mustAgentCodeMkdir(t, filepath.Join(root, "generated"))

	for _, path := range []string{"../escape.txt", ".secret", "generated/new.txt"} {
		if _, _, err := AgentCodeResolveWritePath(root, path, true); err == nil {
			t.Fatalf("unsafe write path %q was accepted", path)
		}
	}
	if _, _, err := AgentCodeResolveWritePath(root, "src/case.txt", false); err == nil ||
		apperror.CodeOf(apperror.Normalize(err)) != apperror.CodeConflict {
		t.Fatalf("case alias was not rejected as a conflict: %v", err)
	}
	mustAgentCodeWrite(t, filepath.Join(root, "binary.bin"), string([]byte{0, 1, 2, 3}))
	if _, err := AgentCodeReadFile(root, "workspace-1", "binary.bin", 1, 10, false); err == nil {
		t.Fatal("binary workspace file was read")
	}
	if _, err := AgentCodeReadFile(root, "workspace-1", "src/Case.txt", 1,
		MaxAgentCodeReadLines+1, false); err == nil {
		t.Fatal("unbounded line range was accepted")
	}
	if _, err := AgentCodeReadFile(root, "workspace-1", "src/Case.txt", 2, 2,
		false); err == nil {
		t.Fatal("line range starting beyond EOF was accepted")
	}
	if text, hash, err := AgentCodeReadMutationSource(root, "src/Case.txt"); err != nil || text != "text" || len(hash) != 64 {
		t.Fatalf("mutation source text=%q hash=%q err=%v", text, hash, err)
	}
}

func TestAgentCodeGrepPaginatesAfterExactLimitAndSkipsBinary(t *testing.T) {
	root := t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(root, "a.txt"), "needle\n")
	mustAgentCodeWrite(t, filepath.Join(root, "b.txt"), "needle\n")
	mustAgentCodeWrite(t, filepath.Join(root, "binary.txt"),
		string([]byte{1, 'n', 'e', 'e', 'd', 'l', 'e', 2}))

	first, err := AgentCodeGrepFiles(root, "workspace-1", "needle", "**", "", 1,
		true, false)
	if err != nil || len(first.Matches) != 1 || !first.Truncated || first.NextCursor == "" {
		t.Fatalf("first exact-limit grep page=%#v err=%v", first, err)
	}
	second, err := AgentCodeGrepFiles(root, "workspace-1", "needle", "**",
		first.NextCursor, 1, true, false)
	if err != nil || len(second.Matches) != 1 || second.Matches[0].Path != "b.txt" {
		t.Fatalf("second exact-limit grep page=%#v err=%v", second, err)
	}
	for _, match := range append(first.Matches, second.Matches...) {
		if match.Path == "binary.txt" {
			t.Fatalf("binary grep match leaked: %#v", match)
		}
	}
}

func TestAgentCodeTargetedSearchKeepsItsDirectoryBudget(t *testing.T) {
	root := t.TempDir()
	// A scan from the repository root runs out of directories before web/src.
	for i := 0; i < MaxAgentCodeScanDirectories; i++ {
		mustAgentCodeMkdir(t, filepath.Join(root, "unrelated", fmt.Sprint(i)))
	}
	const target = "web/src/workspace-tabs.ts"
	mustAgentCodeMkdir(t, filepath.Join(root, "web", "src"))
	mustAgentCodeWrite(t, filepath.Join(root, filepath.FromSlash(target)), "export const tabWidth = 440;\n")
	const pattern = "web/src/workspace-tabs*.ts"
	options := AgentCodeGrepOptions{Query: "^export const tabWidth", Pattern: pattern, Limit: 10, Regex: true}
	scope := []AgentCodeScopePath{{Path: ".", Directory: true}}

	checkGlob := func(page AgentCodeGlob, err error) {
		t.Helper()
		if err != nil || page.Truncated || len(page.Paths) != 1 || page.Paths[0] != target {
			t.Errorf("targeted glob = %+v, %v", page, err)
		}
	}
	checkGrep := func(page AgentCodeGrep, err error) {
		t.Helper()
		if err != nil || page.Truncated || len(page.Matches) != 1 ||
			page.Matches[0].Path != target || page.Matches[0].Line != 1 {
			t.Errorf("targeted grep = %+v, %v", page, err)
		}
	}
	checkGlob(AgentCodeGlobFiles(root, "ws", pattern, "", 10, false))
	checkGlob(AgentCodeScopedGlobFiles(root, "ws", pattern, "", 10, scope))
	checkGrep(AgentCodeSearchLines(root, "ws", options))
	checkGrep(AgentCodeScopedSearchLines(root, "ws", options, scope))

	otherScope := []AgentCodeScopePath{{Path: "unrelated", Directory: true}}
	outside, err := AgentCodeScopedSearchLines(root, "ws", options, otherScope)
	if err != nil || outside.Truncated || outside.ScannedFiles != 0 || len(outside.Matches) != 0 {
		t.Fatalf("out-of-scope prefix = %+v, %v", outside, err)
	}
}

func TestAgentCodeGrepRegexpAndLiteralCursors(t *testing.T) {
	root := t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(root, "main.go"), "Foo12\nfoo42\nfoo[0-9]+\n")
	mustAgentCodeWrite(t, filepath.Join(root, "notes.txt"), "foo33\n")
	options := AgentCodeGrepOptions{Query: `foo[0-9]+`, Pattern: "**/*.go", Limit: 1, Regex: true}
	first, err := AgentCodeSearchLines(root, "ws", options)
	if err != nil || len(first.Matches) != 1 || first.Matches[0].Line != 1 || first.NextCursor == "" {
		t.Fatalf("first regexp page = %+v, %v", first, err)
	}
	options.Cursor = first.NextCursor
	second, err := AgentCodeSearchLines(root, "ws", options)
	if err != nil || len(second.Matches) != 1 || second.Matches[0].Line != 2 || second.NextCursor != "" {
		t.Fatalf("second regexp page = %+v, %v", second, err)
	}
	options.Regex = false
	if _, err := AgentCodeSearchLines(root, "ws", options); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("regexp cursor accepted by literal search: %v", err)
	}
	options.Cursor = ""
	literal, err := AgentCodeSearchLines(root, "ws", options)
	if err != nil || len(literal.Matches) != 1 || literal.Matches[0].Line != 3 {
		t.Fatalf("literal search = %+v, %v", literal, err)
	}
	options.Regex, options.CaseSensitive = true, true
	scoped, err := AgentCodeScopedSearchLines(root, "ws", options, []AgentCodeScopePath{{Path: "main.go"}})
	if err != nil || len(scoped.Matches) != 1 || scoped.Matches[0].Line != 2 {
		t.Fatalf("case-sensitive scoped regexp = %+v, %v", scoped, err)
	}
	options.Query = "["
	if _, err := AgentCodeSearchLines(root, "ws", options); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("invalid regexp = %v", err)
	}
}

func TestAgentCodeRootFingerprintChangesWhenDirectoryIsReplaced(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace")
	mustAgentCodeMkdir(t, root)
	before, err := AgentCodeRootFingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, filepath.Join(parent, "old-workspace")); err != nil {
		t.Fatal(err)
	}
	mustAgentCodeMkdir(t, root)
	after, err := AgentCodeRootFingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatalf("workspace root replacement retained fingerprint %s", before)
	}
}

func TestAgentCodeToolsRejectLinkedWorkspacePaths(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(outside, "secret.txt"), "outside\n")
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := AgentCodeReadFile(root, "workspace-1", "linked/secret.txt", 1, 10,
		false); err == nil || apperror.CodeOf(apperror.Normalize(err)) != apperror.CodePolicyDenied {
		t.Fatalf("linked workspace read was not denied: %v", err)
	}
	if _, _, err := AgentCodeResolveWritePath(root, "linked/new.txt", true); err == nil ||
		apperror.CodeOf(apperror.Normalize(err)) != apperror.CodePolicyDenied {
		t.Fatalf("linked workspace write was not denied: %v", err)
	}
	glob, err := AgentCodeGlobFiles(root, "workspace-1", "**", "", 20, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range glob.Paths {
		if candidate == "linked/secret.txt" {
			t.Fatalf("linked workspace file leaked through glob: %#v", glob)
		}
	}
}

func TestAgentCodeGrepRegexpStaysWithinWorkspace(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	mustAgentCodeWrite(t, filepath.Join(outside, "secret.txt"), "outside\n")
	createWorkspaceDirectoryAlias(t, filepath.Join(root, "linked"), outside)
	grep, err := AgentCodeSearchLines(root, "workspace-1", AgentCodeGrepOptions{Query: "^outside$", Regex: true, Pattern: "**", Limit: 20})
	if err != nil || len(grep.Matches) != 0 {
		t.Fatalf("linked workspace file leaked through regex: %+v, %v", grep, err)
	}
}

func mustAgentCodeMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustAgentCodeWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
