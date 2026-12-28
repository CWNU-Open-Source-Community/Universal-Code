package app

import (
	"regexp"
	"strings"
	"testing"
)

func TestMissingWorkspaceEntriesUseRelativePaths(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	if _, stderr, code := executeTestCommand(t, "workspace", "init", "files"); code != 0 {
		t.Fatal(stderr)
	}
	created, stderr, code := executeTestCommand(t, "session", "create", "--workspace", "files")
	sessionID := sessionIDPattern.FindString(created)
	if code != 0 || sessionID == "" {
		t.Fatalf("create session: %s%s", created, stderr)
	}
	for _, tc := range []struct{ command, slash, kind, prefix string }{
		{"read", "/read", "file", "Workspace read failed: "},
		{"tree", "/ls", "directory", "Workspace list failed: "},
	} {
		want := tc.kind + " does not exist in this workspace: missing"
		_, stderr, code := executeTestCommand(t, "workspace", tc.command, "files", "missing")
		if code != 3 || stderr != "error: "+want+"\n" {
			t.Errorf("workspace %s: exit %d, stderr %q", tc.command, code, stderr)
		}
		stdout, stderr, code := executeTestCommand(t, "session", "send", sessionID, tc.slash+" missing")
		if code != 0 || stderr != "" || strings.TrimSuffix(stdout, "\n") != tc.prefix+want {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.slash, code, stdout, stderr)
		}
	}
}

func TestCLIWorkspaceNamesBindActionsToSeparateProjects(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	cli := func(args ...string) string {
		t.Helper()
		out, stderr, code := executeTestCommand(t, args...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		return out
	}
	names := []string{"课程笔记", "设计稿"}
	for _, name := range names {
		cli("workspace", "init", name)
		show := cli("workspace", "show", name)
		if !strings.Contains(show, "name: "+name+"\n") {
			t.Fatalf("expected %q, got %q", name, show)
		}
		proposed := cli("edit", "propose", "--workspace", name, "--path", "label.txt", "--content", "belongs to: "+name)
		id := regexp.MustCompile(`edit-[0-9]+-[a-f0-9]+`).FindString(proposed)
		if id == "" {
			t.Fatalf("no edit: %s", proposed)
		}
		cli("edit", "approve", id)
	}
	for _, name := range names {
		got := cli("workspace", "read", name, "label.txt")
		if strings.TrimSpace(got) != "belongs to: "+name {
			t.Fatalf("workspace read from wrong project: got %q, want %q", got, name)
		}
	}
}
