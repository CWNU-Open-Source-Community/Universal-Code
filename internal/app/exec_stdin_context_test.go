package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileattachment"
)

// Use only in serial tests, as exec reads process stdin.
func withExecTestStdin(t *testing.T, data string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = old; _ = f.Close() })
}

func TestExecStdinContextKeepsOperatorPromptAndEvidenceSeparate(t *testing.T) {
	a, provider, st := newExecTestApp(t)
	var out bytes.Buffer
	a.out = &out
	const prompt = "Summarize only the first failing test."
	const body = "FIRST_FAILURE_MARKER\r\nAPI_KEY=sk-abcdef1234567890abcdef\r\n"
	withExecTestStdin(t, body)
	if err := a.dispatch(t.Context(), []string{"exec", "--workspace", "exec-ws", "--route", provider.Name() + "/model", "--stdin-context", prompt, "--json"}); err != nil {
		t.Fatal(err)
	}
	var result struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	run, err := st.GetRun(t.Context(), result.RunID)
	if err != nil {
		t.Fatal(err)
	}
	mission, err := st.GetMission(t.Context(), run.MissionID)
	if err != nil || mission.Goal != prompt {
		t.Fatalf("mission goal=%q err=%v", mission.Goal, err)
	}
	msgs, err := st.ListOperatorSteering(t.Context(), run.ID, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Content != prompt {
		t.Fatalf("operator messages=%#v err=%v", msgs, err)
	}
	files, err := st.ListOperatorMessageAttachments(t.Context(), run.ID, msgs[0].ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("attachments=%#v err=%v", files, err)
	}
	meta, raw, err := st.GetWorkspaceFileAttachment(t.Context(), mission.WorkspaceID, files[0].ID)
	if err != nil || meta.Name != "stdin.txt" || meta.MIMEType != "text/plain" || !meta.Redacted || string(raw) != body {
		t.Fatalf("attachment=%#v original match=%v err=%v", meta, string(raw) == body, err)
	}
	visible := provider.deliveredText()
	if !strings.Contains(visible, prompt) || !strings.Contains(visible, "FIRST_FAILURE_MARKER") || strings.Contains(visible, "sk-abcdef1234567890abcdef") {
		t.Fatal("provider did not receive the task and redacted evidence")
	}
}

func TestExecStdinModesRejectAmbiguityBeforeRun(t *testing.T) {
	a, _, st := newExecTestApp(t)
	for _, tc := range []struct {
		name       string
		args       []string
		data, want string
	}{
		{"positional with whole prompt", []string{"--stdin", "task"}, "data", "use --stdin-context"},
		{"both modes", []string{"--stdin", "--stdin-context", "task"}, "data", "use --stdin-context"},
		{"no positional prompt", []string{"--stdin-context"}, "data", "usage:"},
		{"empty prompt", []string{"--stdin"}, "\n", "usage:"},
		{"oversized input", []string{"--stdin-context", "task"}, strings.Repeat("a", fileattachment.MaxBytes+1), "exceeds 5 MiB"},
		{"oversized operator prompt", []string{"--stdin"}, strings.Repeat("a", domain.MaxOperatorSteeringContentBytes+1), "invalid exec prompt"},
		{"five files", []string{"--stdin-context", "task", "--attach", "a", "--attach", "b", "--attach", "c", "--attach", "d"}, "data", "counts as one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withExecTestStdin(t, tc.data)
			err := a.dispatch(t.Context(), append([]string{"exec", "--workspace", "exec-ws"}, tc.args...))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v want %s", err, tc.want)
			}
		})
	}
	if runs, err := st.ListRuns(t.Context(), domain.RunFilter{}); err != nil || len(runs) != 0 {
		t.Fatalf("invalid input created %d runs: %v", len(runs), err)
	}
}

func TestExecDeadlineIncludesWaitingForStdin(t *testing.T) {
	a, _, st := newExecTestApp(t)
	for _, args := range [][]string{{"--stdin"}, {"--stdin-context", "Task"}} {
		t.Run(args[0], func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			defer r.Close()
			old := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = old }()
			// An outer cancellation bounds a regression without mistaking it
			// for the distinct command deadline under test.
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			timer := time.AfterFunc(2*time.Second, cancel)
			defer timer.Stop()
			err = a.dispatch(ctx, append([]string{"exec", "--workspace", "exec-ws", "--timeout", "50ms"}, args...))
			if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				t.Fatalf("exec deadline: %v (outer context %v)", err, ctx.Err())
			}
		})
	}
	if runs, err := st.ListRuns(t.Context(), domain.RunFilter{}); err != nil || len(runs) != 0 {
		t.Fatalf("idle input created %d runs: %v", len(runs), err)
	}
}
