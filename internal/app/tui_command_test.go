package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTUICommandOpensExactRunSnapshot(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	if _, stderr, code := executeTestCommand(t, "workspace", "init", "tui-run"); code != 0 {
		t.Fatalf("workspace init failed: %s", stderr)
	}
	created, stderr, code := executeTestCommand(t, "run", "create", "open this Run in TUI",
		"--workspace", "tui-run", "--profile", "review")
	if code != 0 {
		t.Fatalf("Run creation failed: %s", stderr)
	}
	runID := runIDPattern.FindString(created)
	sessionID := sessionIDPattern.FindString(created)
	if runID == "" || sessionID == "" {
		t.Fatalf("missing Run identities: %s", created)
	}
	snapshot, stderr, code := executeTestCommand(t, "tui", "--run", runID, "--print")
	if code != 0 || stderr != "" || !strings.Contains(snapshot, "run="+runID) ||
		!strings.Contains(snapshot, "status=created") {
		t.Fatalf("exact Run TUI snapshot failed: code=%d stderr=%s snapshot=%s",
			code, stderr, snapshot)
	}
	_, stderr, code = executeTestCommand(t, "tui", "--run", runID,
		"--session", sessionID, "--print")
	if code == 0 || !strings.Contains(stderr, "cannot be used together") {
		t.Fatalf("conflicting TUI identities were accepted: code=%d stderr=%s", code, stderr)
	}
}

func TestCLIHelpListsRunFirstTUISelectors(t *testing.T) {
	stdout, stderr, code := executeTestCommand(t, "help")
	if code != 0 || stderr != "" ||
		!strings.Contains(stdout, "tui [--run <run-id> | --session <session-id>] [--print]") {
		t.Fatalf("Run-first TUI selectors are missing from help: code=%d stderr=%s stdout=%s",
			code, stderr, stdout)
	}
}

func TestTUIResumeValidatesWorkspaceWithoutCreatingOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	for _, ws := range []string{"alpha", "中文乙"} {
		if _, err, code := executeTestCommand(t, "workspace", "init", ws); code != 0 {
			t.Fatal(err)
		}
	}
	created, stderr, code := executeTestCommand(t, "run", "create", "scope probe", "--workspace", "中文乙", "--profile", "review")
	if code != 0 {
		t.Fatal(stderr)
	}
	rid, sid := runIDPattern.FindString(created), sessionIDPattern.FindString(created)
	if rid == "" || sid == "" {
		t.Fatal(created)
	}
	for _, selector := range [][]string{{"--session", sid}, {"--run", rid}} {
		for _, scope := range []string{"alpha", "must-not-create", ""} {
			out, _, code := executeTestCommand(t, "tui", selector[0], selector[1], "--workspace", scope, "--print")
			if code == 0 || out != "" {
				t.Fatalf("%s scope %q unexpectedly opened %q", selector[0], scope, out)
			}
		}
		out, err, code := executeTestCommand(t, "tui", selector[0], selector[1], "--workspace", "中文乙", "--print")
		if code != 0 || !strings.Contains(out, rid) {
			t.Fatalf("correct binding: code %d out %s err %s", code, out, err)
		}
	}
	for _, args := range [][]string{{"--run", ""}, {"--session", " "}, {"--run", "", "--session", sid}, {"--session", sid, "typo"}} {
		argv := append([]string{"tui", "--print", "--workspace", "must-not-create"}, args...)
		if out, _, code := executeTestCommand(t, argv...); code == 0 || out != "" {
			t.Fatalf("malformed selection %q created a workspace: code=%d out=%q", args, code, out)
		}
	}

	if _, err := os.Stat(filepath.Join(home, "workspaces", "must-not-create")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created directory while resuming: %v", err)
	}
	if _, err, code := executeTestCommand(t, "tui", "--workspace", "new-tui-project", "--print"); code != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "workspaces", "new-tui-project")); err != nil {
		t.Fatal(err)
	}
}
