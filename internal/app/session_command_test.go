package app

import (
	"strings"
	"testing"
)

func TestSessionHistoryMissingSessionIsNotFound(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	_, stderr, code := executeTestCommand(t, "session", "history", "sess-missing")
	if code != 3 || stderr == "" {
		t.Fatalf("history of a missing session must fail with not-found exit 3: stderr=%q code=%d", stderr, code)
	}
}

func TestSessionHistoryExistingEmptySessionStillReportsNoMessages(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	created, stderr, code := executeTestCommand(t, "session", "create", "history probe")
	if code != 0 {
		t.Fatalf("session create failed: %s", stderr)
	}
	sessionID := strings.Fields(strings.SplitN(created, "\n", 2)[0])[1]
	if !strings.HasPrefix(sessionID, "sess-") {
		t.Fatalf("session id missing from create output: %q", created)
	}
	stdout, stderr, code := executeTestCommand(t, "session", "history", sessionID)
	if code != 0 || stderr != "" || stdout != "no messages\n" {
		t.Fatalf("existing empty session must report no messages: stdout=%q stderr=%q code=%d", stdout, stderr, code)
	}
}

func TestSessionListFiltersBeforeLimitingAndPreservesBareListing(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	must := func(args ...string) string {
		t.Helper()
		stdout, stderr, code := executeTestCommand(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v: code=%d stderr=%q", args, code, stderr)
		}
		return stdout
	}
	for _, project := range []string{"alpha", "alpha 设计", "空项目"} {
		must("workspace", "init", project)
	}
	must("session", "create", "--workspace", "alpha 设计", "--title", "first-projected-session")
	must("session", "create", "--workspace", "alpha 设计", "--title", "latest-projected-session")
	must("session", "create", "--workspace", "alpha", "--title", "neighbor-session")
	must("session", "create", "--title", "standalone-unattached")
	rows := func(stdout string) []string {
		t.Helper()
		var titles []string
		for line := range strings.SplitSeq(strings.TrimSuffix(stdout, "\n"), "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) != 4 {
				t.Fatalf("invalid legacy TSV row: %q", line)
			}
			titles = append(titles, fields[3])
		}
		return titles
	}
	all := rows(must("session", "list"))
	if strings.Join(all, "|") != "standalone-unattached|neighbor-session|latest-projected-session|first-projected-session" {
		t.Fatalf("bare list order or scope changed: %q", all)
	}
	filtered := rows(must("session", "list", "--limit=1", "--workspace", "alpha 设计"))
	if len(filtered) != 1 || filtered[0] != "latest-projected-session" {
		t.Fatalf("workspace filter was not applied before limit: %q", filtered)
	}
	neighbors := rows(must("session", "list", "--workspace=alpha"))
	if len(neighbors) != 1 || neighbors[0] != "neighbor-session" {
		t.Fatalf("neighbor workspace data was mixed with the exact scope: %q", neighbors)
	}
	if got := must("session", "list", "--workspace", "空项目"); got != "no sessions\n" {
		t.Fatalf("empty workspace listed unrelated sessions: %q", got)
	}
	for _, args := range [][]string{
		{"--unknown-scope"}, {"--workspace"}, {"--workspace="}, {"--limit"}, {"--limit", "zero"}, {"--limit=%wrong"},
		{"--limit", "0"}, {"--limit=-1"}, {"--limit=501"}, {"unparsed-positional"},
	} {
		stdout, stderr, code := executeTestCommand(t, append([]string{"session", "list"}, args...)...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("bad arguments %v: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	stdout, _, code := executeTestCommand(t, "session", "list", "--workspace=missing-project")
	if code == 0 || stdout != "" {
		t.Fatalf("unknown workspace unexpectedly selected sessions: code=%d stdout=%q", code, stdout)
	}
}
