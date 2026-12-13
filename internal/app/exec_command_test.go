package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileattachment"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestExecUsageMatchesRegisteredFlags(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	_, stderr, code := executeTestCommand(t, "exec")
	usage, ok := strings.CutPrefix(strings.TrimSpace(stderr), "error: usage: ")
	if code != 2 || !ok || usage == "" {
		t.Fatalf("exec without a prompt: code=%d stderr=%q", code, stderr)
	}
	help, err := dispatchForOutput(t, "help", "exec")
	if err != nil || !strings.Contains(help, "\nusage: "+usage+"\n") {
		t.Fatalf("help exec differs from the missing-prompt usage: help=%q err=%v", help, err)
	}

	// Go's FlagSet prints every registered option, including repeatable flags.
	_, flagHelp, _ := executeTestCommand(t, "exec", "--help")
	var registered []string
	for _, match := range regexp.MustCompile(`(?m)^  -([a-zA-Z0-9_-]+)`).FindAllStringSubmatch(flagHelp, -1) {
		registered = append(registered, "--"+match[1])
	}
	if len(registered) == 0 {
		t.Fatalf("no registered flags found in exec --help: %q", flagHelp)
	}
	documented := regexp.MustCompile(`--[a-zA-Z0-9_-]+`).FindAllString(usage, -1)
	slices.Sort(documented)
	slices.Sort(registered)
	if !slices.Equal(registered, documented) {
		t.Errorf("exec usage flags = %v, registered flags = %v", documented, registered)
	}
}

func TestClipExecGoalPreservesUTF8Boundaries(t *testing.T) {
	prompt := strings.Repeat("长", 3000) // 9000 bytes of multi-byte content
	clipped := clipExecGoal(prompt)
	if len(clipped) > domain.MaxRunCreationGoalBytes {
		t.Fatalf("clipped goal exceeded the limit: %d", len(clipped))
	}
	if !utf8.ValidString(clipped) {
		t.Fatal("clipped goal is not valid UTF-8")
	}
	if !strings.HasPrefix(prompt, clipped) {
		t.Fatal("clipped goal is not a prefix of the prompt")
	}
	short := clipExecGoal("short prompt")
	if short != "short prompt" {
		t.Fatalf("short prompt was modified: %q", short)
	}
}

type execTestProvider struct {
	response string
	mu       sync.Mutex
	requests []llm.ChatRequest
}

// recordChat keeps the model-visible context of every request so tests can
// assert that fixed instructions were actually delivered to the model.
func (p *execTestProvider) recordChat(_ context.Context,
	request llm.ChatRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	request.Tools = append([]llm.ToolSpec(nil), request.Tools...)
	request.Messages = append([]llm.Message(nil), request.Messages...)
	p.requests = append(p.requests, request)
}

func (p *execTestProvider) deliveredText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var visible strings.Builder
	for _, request := range p.requests {
		for _, message := range request.Messages {
			visible.WriteString(message.Role)
			visible.WriteString("\n")
			visible.WriteString(message.Content)
			visible.WriteString("\n")
		}
	}
	return visible.String()
}

func (p *execTestProvider) Name() string { return "exec-test-provider" }
func (p *execTestProvider) ListModels(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "model"}}, nil
}
func (p *execTestProvider) Chat(ctx context.Context, request llm.ChatRequest) (*llm.ChatResponse, error) {
	p.recordChat(ctx, request)
	return &llm.ChatResponse{
		Text:     p.response,
		Provider: p.Name(),
		Model:    "model",
		Usage:    llm.Usage{InputTokens: 3, OutputTokens: 5, TotalTokens: 8},
	}, nil
}
func (p *execTestProvider) StreamChat(ctx context.Context, req llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	resp, err := p.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan llm.ChatChunk, 2)
	ch <- llm.ChatChunk{Text: resp.Text}
	ch <- llm.FinalChatChunk(resp)
	close(ch)
	return ch, nil
}
func (p *execTestProvider) SupportsTools(string) bool    { return false }
func (p *execTestProvider) SupportsVision(string) bool   { return false }
func (p *execTestProvider) SupportsJSONMode(string) bool { return true }

func TestExecJSONOutputWithUnfinishedTurnExitsNonZero(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	encoded, err := json.Marshal(domain.RootAction{
		Version: domain.RootLifecycleVersion,
		Kind:    domain.RootActionContinue,
		Message: "Incomplete task message",
	})
	if err != nil {
		t.Fatal(err)
	}

	provider := &execTestProvider{response: string(encoded)}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)

	var out, errOut bytes.Buffer
	checker := policy.NewDefaultChecker()
	a := &App{
		home:    home,
		out:     &out,
		errOut:  &errOut,
		store:   st,
		router:  router,
		checker: checker,
	}

	// Run exec with --json and --max-turns 1 so the supervisor stops with root_wait or pause
	err = a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws",
		"--route", provider.Name() + "/model",
		"--max-turns", "1",
		"--json",
		"Do something incomplete",
	})
	if err == nil {
		t.Fatal("execCommand with unfinished turn returned nil error for --json mode")
	}

	if !strings.Contains(err.Error(), "exec turn did not finish") {
		t.Fatalf("expected 'exec turn did not finish' error, got: %v", err)
	}

	// Ensure JSON was still emitted to output
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse emitted JSON output: %v, raw output: %s", err, out.String())
	}
	if result["stop_reason"] == "turn_finish" {
		t.Fatalf("stop_reason should not be turn_finish, got: %v", result["stop_reason"])
	}
	if fmt.Sprint(result["reply"]) != "Incomplete task message" {
		t.Fatalf("expected reply 'Incomplete task message', got: %v", result["reply"])
	}
}

func TestNormalizeExecInstructions(t *testing.T) {
	long := strings.Repeat("说", domain.MaxThreadContextPinRunes+1)
	for _, item := range []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "unset flag", raw: "", want: ""},
		{name: "trims surrounding space", raw: "  Always answer in JSON.  ", want: "Always answer in JSON."},
		{name: "whitespace only fails loudly", raw: "   ", wantErr: "requires nonempty text"},
		{name: "rune cap mirrors context pins", raw: long, wantErr: "context pin text exceeds"},
		{name: "NUL rejected", raw: "answer\x00now", wantErr: "context pin text"},
		{name: "protected secrets rejected", raw: "use key sk-abcdef1234567890abcdef", wantErr: "protected secrets"},
	} {
		t.Run(item.name, func(t *testing.T) {
			got, err := normalizeExecInstructions(item.raw)
			if item.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), item.wantErr) {
					t.Fatalf("normalizeExecInstructions(%q) error=%v, want containing %q", item.raw, err, item.wantErr)
				}
				return
			}
			if err != nil || got != item.want {
				t.Fatalf("normalizeExecInstructions(%q) = (%q, %v), want %q", item.raw, got, err, item.want)
			}
		})
	}
}

func newExecTestApp(t *testing.T) (*App, *execTestProvider, *store.SQLiteStore) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionFinish,
		Message: "Task complete under the fixed instructions.", Summary: "Done"})
	if err != nil {
		t.Fatal(err)
	}
	provider := &execTestProvider{response: string(encoded)}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}
	return a, provider, st
}

func TestExecInstructionsFixesThreadContextPinAndDeliversIt(t *testing.T) {
	a, provider, st := newExecTestApp(t)
	var out bytes.Buffer
	a.out = &out
	const fixed = "Always answer in JSON."

	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--instructions", fixed, "--json", "Summarize the workspace README"})
	if err != nil {
		t.Fatalf("exec with fixed instructions failed: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse exec JSON output: %v, raw: %s", err, out.String())
	}
	runID := fmt.Sprint(result["run_id"])
	if runID == "" {
		t.Fatalf("run_id missing from exec JSON output: %s", out.String())
	}

	state, err := st.ThreadContextPinsForRun(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Pins) != 1 {
		t.Fatalf("expected exactly one fixed context pin, got %d", len(state.Pins))
	}
	pin := state.Pins[0]
	if pin.Status != "active" || pin.Text != fixed || pin.CreatedBy != "cli_exec_operator" ||
		pin.SourceKind != "operator_input" {
		t.Fatalf("fixed pin mismatch: status=%s created_by=%s source=%s text=%q",
			pin.Status, pin.CreatedBy, pin.SourceKind, pin.Text)
	}
	if pin.ContentSHA256 == "" || pin.Version < 1 {
		t.Fatalf("fixed pin integrity fields missing: version=%d sha=%q", pin.Version, pin.ContentSHA256)
	}

	// The pin text must reach the model context, not only the durable state.
	if !strings.Contains(provider.deliveredText(), fixed) {
		t.Fatal("fixed instructions were never delivered to the model context")
	}
}

func TestExecInstructionsWhitespaceOnlyFailsBeforeRunCreation(t *testing.T) {
	a, provider, _ := newExecTestApp(t)
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--instructions", "   ", "Any task"})
	if err == nil || !strings.Contains(err.Error(), "requires nonempty text") {
		t.Fatalf("whitespace-only --instructions must fail loudly, got: %v", err)
	}
}

// execFinishResponse builds a supervisor finish response with the given
// public reply text.
func execFinishResponse(message string) string {
	encoded, err := json.Marshal(domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionFinish,
		Message: message, Summary: "Done"})
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func newExecLastMessageTestApp(t *testing.T) (*App, *execTestProvider, string) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-last-message-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	provider := &execTestProvider{response: execFinishResponse("first reply")}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}
	return a, provider, home
}

func TestExecOutputLastMessageWritesReply(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	target := filepath.Join(t.TempDir(), "last-message.txt")

	var out bytes.Buffer
	a.out = &out
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--output-last-message", target, "--json", "Any task"}); err != nil {
		t.Fatalf("exec with --output-last-message failed: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != "first reply" {
		t.Fatalf("last-message file mismatch: %q", string(written))
	}
	// The standard output contract is unchanged: --json still carries the
	// reply alongside the file.
	var result struct {
		Reply string `json:"reply"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse exec JSON: %v, raw: %s", err, out.String())
	}
	if result.Reply != "first reply" {
		t.Fatalf("stdout reply mismatch: %+v", result)
	}
}

func TestExecOutputLastMessageRejectsSurroundingWhitespaceBeforeExecution(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	target := filepath.Join(t.TempDir(), "reply.txt")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, requested := range []string{" " + target, target + " ", "\t" + target, " "} {
		err := a.execCommand(t.Context(), []string{
			"--workspace", "exec-ws", "--route", provider.Name() + "/model",
			"--output-last-message", requested, "Any task"})
		if err == nil || !strings.Contains(err.Error(), "surrounding whitespace") {
			t.Fatalf("output path %q must fail before execution, got %v", requested, err)
		}
	}
	written, err := os.ReadFile(target)
	if err != nil || string(written) != "original" {
		t.Fatalf("existing output was changed: %q, error=%v", written, err)
	}
	if delivered := provider.deliveredText(); delivered != "" {
		t.Fatal("invalid output path executed the model")
	}
}

func TestExecOutputLastMessageWriteFailureFailsBeforeOutput(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	missingDir := filepath.Join(t.TempDir(), "does-not-exist", "last-message.txt")

	var out, errOut bytes.Buffer
	a.out = &out
	a.errOut = &errOut
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--output-last-message", missingDir, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "--output-last-message") {
		t.Fatalf("failed write must fail the command with the flag named, got: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("no reply may reach stdout when the write failed, got: %s", out.String())
	}
}

func TestExecOutputLastMessagePreservesAnExistingFilesMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced on Windows")
	}
	a, provider, _ := newExecLastMessageTestApp(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "last-message.txt")
	if err := os.WriteFile(target, []byte("previous reply"), 0o644); err != nil {
		t.Fatal(err)
	}
	// WriteFile applies the caller's umask on create; pin the mode so the
	// preservation assertion is independent of it.
	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	a.out = &out
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--output-last-message", target, "Any task"}); err != nil {
		t.Fatalf("exec with --output-last-message failed: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("replaced file lost the existing mode: %v", info.Mode().Perm())
	}
}

func TestExecOutputLastMessageRenameFailureLeavesNoStagedFile(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	dir := t.TempDir()
	// A directory at the target path makes the final rename fail
	// deterministically on both platforms.
	target := filepath.Join(dir, "last-message.txt")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	a.out = &out
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--output-last-message", target, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "--output-last-message") {
		t.Fatalf("failed rename must fail the command with the flag named, got: %v", err)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("staged temp file left behind: %s", entry.Name())
		}
	}
}

func TestExecOutputLastMessageAtomicReplaceKeepsDirectoryClean(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "last-message.txt")
	if err := os.WriteFile(target, []byte("previous reply"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	a.out = &out
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--output-last-message", target, "Any task"}); err != nil {
		t.Fatalf("exec with --output-last-message failed: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil || string(written) != "first reply" {
		t.Fatalf("atomic replace mismatch: %q %v", written, err)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 1 || entries[0].Name() != "last-message.txt" {
		t.Fatalf("staged temp file left behind after success: %v", entries)
	}
}

func TestExecOutputLastMessageRecordsPauseReply(t *testing.T) {
	a, provider, _ := newExecLastMessageTestApp(t)
	// A continue action never reports finish, so the turn pauses with no
	// committed reply for this invocation.
	provider.response = `{"version":"root_lifecycle.v1","action":"continue","message":"Incomplete task message"}`
	target := filepath.Join(t.TempDir(), "last-message.txt")

	var out bytes.Buffer
	a.out = &out
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--max-turns", "1", "--output-last-message", target, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "exec turn did not finish") {
		t.Fatalf("paused turn must exit non-zero, got: %v", err)
	}
	written, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("paused turn must still record the file: %v", readErr)
	}
	// The wait action commits its public message as the reply before the
	// pause, so the file records that committed text — the same text stdout
	// would carry.
	if string(written) != "Incomplete task message" {
		t.Fatalf("paused turn must record its committed reply, got %q", string(written))
	}
}

func newExecContinueTestApp(t *testing.T) (*App, *execTestProvider, *store.SQLiteStore) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-continue-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	provider := &execTestProvider{response: execFinishResponse("first reply")}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}
	return a, provider, st
}

func TestExecContinueDeliversFollowUpTurnOnRunningRun(t *testing.T) {
	a, provider, st := newExecContinueTestApp(t)

	var first, second bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--json", "First task"}); err != nil {
		t.Fatalf("fresh exec failed: %v", err)
	}
	var created struct {
		RunID    string `json:"run_id"`
		ThreadID string `json:"thread_id"`
		Reply    string `json:"reply"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatalf("failed to parse fresh exec JSON: %v, raw: %s", err, first.String())
	}
	if created.ThreadID == "" || created.Reply != "first reply" {
		t.Fatalf("fresh exec output mismatch: %+v", created)
	}

	provider.response = execFinishResponse("second reply")
	a.out = &second
	if err := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--route", provider.Name() + "/model",
		"--json", "Second task"}); err != nil {
		t.Fatalf("continue exec failed: %v", err)
	}
	var continued struct {
		RunID string `json:"run_id"`
		Reply string `json:"reply"`
	}
	if err := json.Unmarshal(second.Bytes(), &continued); err != nil {
		t.Fatalf("failed to parse continue JSON: %v, raw: %s", err, second.String())
	}
	if continued.Reply != "second reply" {
		t.Fatalf("continue reply mismatch: %+v", continued)
	}
	if continued.RunID != created.RunID {
		t.Fatalf("follow-up turn on a running Run must reuse the Run: got successor %s",
			continued.RunID)
	}
	runs, err := st.ListRuns(t.Context(), domain.RunFilter{})
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected exactly one Run after steering-style continue, got %d err=%v",
			len(runs), err)
	}
}

func TestExecContinueCreatesSuccessorForTerminalRun(t *testing.T) {
	a, provider, st := newExecContinueTestApp(t)

	var first, second bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--json", "First task"}); err != nil {
		t.Fatalf("fresh exec failed: %v", err)
	}
	var created struct {
		RunID    string `json:"run_id"`
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatalf("failed to parse fresh exec JSON: %v", err)
	}
	if _, err := application.NewRunService(st).Cancel(t.Context(), created.RunID); err != nil {
		t.Fatalf("cancel failed: %v", err)
	}

	provider.response = execFinishResponse("successor reply")
	a.out = &second
	if err := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--route", provider.Name() + "/model",
		"--json", "Second task"}); err != nil {
		t.Fatalf("continue exec on a terminal Run failed: %v", err)
	}
	var continued struct {
		RunID string `json:"run_id"`
		Reply string `json:"reply"`
	}
	if err := json.Unmarshal(second.Bytes(), &continued); err != nil {
		t.Fatalf("failed to parse continue JSON: %v, raw: %s", err, second.String())
	}
	if continued.Reply != "successor reply" || continued.RunID == created.RunID {
		t.Fatalf("terminal continue must create a successor Run: run=%s reply=%q",
			continued.RunID, continued.Reply)
	}
}

func TestExecContinueUnknownThreadFailsClearly(t *testing.T) {
	a, provider, _ := newExecContinueTestApp(t)
	err := a.execCommand(t.Context(), []string{
		"--continue", "thread-does-not-exist", "--route", provider.Name() + "/model",
		"Any task"})
	if err == nil {
		t.Fatal("continuing an unknown Thread must fail")
	}
	message := err.Error()
	if !strings.Contains(message, "not found") {
		t.Fatalf("unknown-thread error must be a clear not-found, got: %v", err)
	}
	if strings.Contains(message, "sql: no rows") {
		t.Fatalf("raw SQL error leaked to the operator: %v", err)
	}
}

func TestExecContinueArchivedThreadFailsClearly(t *testing.T) {
	a, provider, st := newExecContinueTestApp(t)

	var first bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--json", "First task"}); err != nil {
		t.Fatalf("fresh exec failed: %v", err)
	}
	var created struct {
		RunID    string `json:"run_id"`
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatalf("failed to parse fresh exec JSON: %v", err)
	}

	// Archive the Thread via the same store the exec used.
	threadRecord, threadErr := st.GetThread(t.Context(), created.ThreadID)
	if threadErr != nil {
		t.Fatal(threadErr)
	}
	_, transitionErr := application.NewThreadService(st).Transition(t.Context(), created.ThreadID,
		domain.ThreadLifecycleAction("archive"), threadRecord.Version, "test_operator", "test-archive-0001")
	if transitionErr != nil {
		t.Fatalf("archive failed: %v", transitionErr)
	}

	continueErr := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--route", provider.Name() + "/model",
		"Any task"})
	if continueErr == nil {
		t.Fatal("continuing an archived Thread must fail")
	}
	if !strings.Contains(continueErr.Error(), "archived") {
		t.Fatalf("archived Thread error must mention the status, got: %v", continueErr)
	}
	if strings.Contains(continueErr.Error(), "sql: no rows") {
		t.Fatalf("raw SQL error leaked: %v", continueErr)
	}
}

// cancellingExecProvider blocks inside the model call until the invocation
// context is cancelled, mimicking an interruption arriving mid-turn. Both
// model entry points block: the turn machinery streams by default, and the
// promoted StreamChat of the embedded fixture would otherwise dispatch to the
// embedded fixture's own immediate response.
type cancellingExecProvider struct {
	execTestProvider
	started     chan struct{}
	arriveConce sync.Once
}

// arrive reports the first model entry exactly once, even if the machinery
// ever retries or races the two entry points.
func (p *cancellingExecProvider) arrive() {
	p.arriveConce.Do(func() { close(p.started) })
}

func (p *cancellingExecProvider) Chat(ctx context.Context,
	request llm.ChatRequest) (*llm.ChatResponse, error) {
	p.arrive()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (p *cancellingExecProvider) StreamChat(ctx context.Context,
	request llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	p.arrive()
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestExecCancellationKeepsRunRecoverable(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	provider := &cancellingExecProvider{started: make(chan struct{})}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- a.execCommand(ctx, []string{
			"--workspace", "exec-ws", "--route", provider.Name() + "/model",
			"Long running task"})
	}()

	select {
	case <-provider.started:
	case <-time.After(10 * time.Second):
		t.Fatal("exec never reached the model call")
	}
	cancel()
	var execErr error
	select {
	case execErr = <-errCh:
	case <-time.After(60 * time.Second):
		t.Fatal("exec did not return after cancellation")
	}
	if execErr == nil || apperror.CodeOf(execErr) != apperror.CodeCancelled {
		t.Fatalf("cancelled exec must surface the cancelled code, got: %v", execErr)
	}

	// The durable Run is recoverable, not orphaned: the handoff failure was
	// recorded through a detached context and the Run keeps its lifecycle.
	runs, err := st.ListRuns(t.Context(), domain.RunFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected exactly one Run after cancellation, got %d", len(runs))
	}
	if runs[0].Terminal() {
		t.Fatalf("cancelled Run must stay recoverable, got status %s", runs[0].Status)
	}
}

func TestExecJSONOutputIncludesUsage(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID: "exec-usage-ws", Name: "exec-usage-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	encoded, err := json.Marshal(domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionFinish,
		Message: "Task completed successfully.", Summary: "Done"})
	if err != nil {
		t.Fatal(err)
	}
	provider := &execTestProvider{response: string(encoded)}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)

	var out, errOut bytes.Buffer
	a := &App{home: home, out: &out, errOut: &errOut, store: st, router: router,
		checker: policy.NewDefaultChecker()}

	execErr := a.execCommand(t.Context(), []string{
		"--workspace", "exec-usage-ws",
		"--route", provider.Name() + "/model",
		"--json",
		"Complete the task",
	})
	if execErr != nil {
		t.Fatalf("exec with --json failed: %v", execErr)
	}
	_ = provider

	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON output: %v, raw: %s", err, out.String())
	}

	usage, ok := result["usage"].(map[string]any)
	if !ok {
		t.Fatalf("usage object missing from JSON output: %v", result)
	}
	if usage["total_tokens"] == nil {
		t.Fatal("usage.total_tokens is missing")
	}
	if usage["duration_ms"] == nil {
		t.Fatal("usage.duration_ms is missing")
	}
	if usage["turns"] == nil {
		t.Fatal("usage.turns is missing")
	}
	if result["reply"] != "Task completed successfully." {
		t.Fatalf("reply mismatch: %v", result["reply"])
	}
	if result["stop_reason"] != "turn_finish" {
		t.Fatalf("a finished turn must report turn_finish, got: %v", result["stop_reason"])
	}
}

func TestExecContinueUsageCountsOnlyThisInvocation(t *testing.T) {
	a, provider, _ := newExecContinueTestApp(t)
	var first, second bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model", "--json", "First task"}); err != nil {
		t.Fatal(err)
	}
	var created struct {
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	a.out = &second
	if err := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--json", "Second task"}); err != nil {
		t.Fatal(err)
	}
	var continued struct {
		Usage struct {
			Turns       int `json:"turns"`
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(second.Bytes(), &continued); err != nil {
		t.Fatal(err)
	}
	if continued.Usage.Turns != 1 || continued.Usage.TotalTokens != 8 {
		t.Fatalf("usage must include only the second invocation: %+v", continued.Usage)
	}
}

// attachRecordingProvider records every model request so the attachment
// delivery can be asserted on the actual model input. It is deliberately a
// separate type from execTestProvider: the sibling exec branches extend that
// fixture independently, and keeping this recording local avoids stacked
// merge conflicts.
type attachRecordingProvider struct {
	execTestProvider
	mu       sync.Mutex
	requests []llm.ChatRequest
}

func (p *attachRecordingProvider) record(ctx context.Context, request llm.ChatRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	request.Messages = append([]llm.Message(nil), request.Messages...)
	p.requests = append(p.requests, request)
}

func (p *attachRecordingProvider) deliveredText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var visible strings.Builder
	for _, request := range p.requests {
		for _, message := range request.Messages {
			visible.WriteString(message.Content)
			visible.WriteString("\n")
		}
	}
	return visible.String()
}

func (p *attachRecordingProvider) Chat(ctx context.Context,
	request llm.ChatRequest) (*llm.ChatResponse, error) {
	p.record(ctx, request)
	return p.execTestProvider.Chat(ctx, request)
}

func (p *attachRecordingProvider) StreamChat(ctx context.Context,
	request llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	p.record(ctx, request)
	return p.execTestProvider.StreamChat(ctx, request)
}

func TestExecAttachDeliversAttachmentToModelContext(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-attach-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(t.TempDir(), "build-output.txt")
	const logBody = "FAILED: TestParserHandlesUnicode expected 42 got 41"
	if err := os.WriteFile(logFile, []byte(logBody), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := &attachRecordingProvider{execTestProvider: execTestProvider{
		response: execFinishResponse("attachment reply")}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}

	var out bytes.Buffer
	a.out = &out
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", logFile, "--json", "Diagnose the attached build log"}); err != nil {
		t.Fatalf("exec with attachment failed: %v", err)
	}
	var result struct {
		RunID string `json:"run_id"`
		Reply string `json:"reply"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse exec JSON: %v, raw: %s", err, out.String())
	}
	if result.Reply != "attachment reply" {
		t.Fatalf("unexpected reply: %+v", result)
	}
	// The attachment's readable text must reach the model context as
	// untrusted evidence, not only sit in workspace storage.
	if !strings.Contains(provider.deliveredText(), logBody) {
		t.Fatal("attached file content was never delivered to the model context")
	}
}

func TestExecAttachContinueResolvesWorkspaceFromRun(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-attach-cont-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	provider := &attachRecordingProvider{execTestProvider: execTestProvider{
		response: execFinishResponse("first reply")}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}

	var first, second bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--json", "First task"}); err != nil {
		t.Fatalf("fresh exec failed: %v", err)
	}
	var created struct {
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatalf("failed to parse fresh exec JSON: %v", err)
	}

	notesFile := filepath.Join(t.TempDir(), "notes.md")
	const notesBody = "Retry matrix: run the parser suite three times before concluding flakiness."
	if err := os.WriteFile(notesFile, []byte(notesBody), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.response = execFinishResponse("second reply")
	a.out = &second
	if err := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--route", provider.Name() + "/model",
		"--attach", notesFile, "--json", "Second task with notes attached"}); err != nil {
		t.Fatalf("continue exec with attachment failed: %v", err)
	}
	if !strings.Contains(provider.deliveredText(), notesBody) {
		t.Fatal("attachment on a continued Thread was never delivered to the model context")
	}
}

func TestExecAttachRejectsBadInput(t *testing.T) {
	a, provider, _ := newExecContinueTestApp(t)
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", filepath.Join(t.TempDir(), "missing.txt"), "Any task"}); err == nil ||
		!strings.Contains(err.Error(), "missing.txt") {
		t.Fatalf("missing attachment must fail with the path named, got: %v", err)
	}
	tooMany := []string{"--workspace", "exec-ws", "--route", provider.Name() + "/model", "Any task"}
	for i := 0; i < domain.MaxThreadMessageAttachments+1; i++ {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("f%d.txt", i))
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		tooMany = append(tooMany, "--attach", path)
	}
	err := a.execCommand(t.Context(), tooMany)
	if err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("more than the attachment cap must fail loudly, got: %v", err)
	}

	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", "", "Any task"}); err == nil ||
		!strings.Contains(err.Error(), "requires a file path") {
		t.Fatalf("empty --attach value must fail loudly, got: %v", err)
	}

	oversized := filepath.Join(t.TempDir(), "huge.bin")
	if err := os.WriteFile(oversized, make([]byte, 5*1024*1024+1), 0o600); err != nil {
		t.Fatal(err)
	}
	err = a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", oversized, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "5 MiB") {
		t.Fatalf("oversized attachment must fail with the size cap, got: %v", err)
	}
}

// imageRecordingProvider records model requests and claims vision support,
// so the image evidence delivery can be asserted end to end.
type imageRecordingProvider struct {
	execTestProvider
	mu       sync.Mutex
	requests []llm.ChatRequest
}

func (p *imageRecordingProvider) record(ctx context.Context, request llm.ChatRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	request.Messages = append([]llm.Message(nil), request.Messages...)
	p.requests = append(p.requests, request)
}

func (p *imageRecordingProvider) imageParts() []llm.ImagePart {
	p.mu.Lock()
	defer p.mu.Unlock()
	var parts []llm.ImagePart
	for _, request := range p.requests {
		for _, message := range request.Messages {
			parts = append(parts, message.Images...)
		}
	}
	return parts
}

func (p *imageRecordingProvider) SupportsVision(string) bool { return true }

// DescribeVision satisfies the VisionDescriber contract: protocol support
// alone is not evidence of model vision support, so the capability check
// consults this exact-provenance describer rather than SupportsVision.
func (p *imageRecordingProvider) DescribeVision(string) llm.VisionCapability {
	return llm.VisionCapability{State: llm.VisionSupported, Source: "provider_metadata"}
}

func (p *imageRecordingProvider) Chat(ctx context.Context,
	request llm.ChatRequest) (*llm.ChatResponse, error) {
	p.record(ctx, request)
	return p.execTestProvider.Chat(ctx, request)
}

func (p *imageRecordingProvider) StreamChat(ctx context.Context,
	request llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	p.record(ctx, request)
	return p.execTestProvider.StreamChat(ctx, request)
}

func writeTinyPNG(t *testing.T) ([]byte, string) {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			picture.Set(x, y, color.RGBA{R: uint8(x * 31), G: uint8(y * 31), B: 200, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes(), "image/png"
}

func newExecImageTestApp(t *testing.T) (*App, *imageRecordingProvider, *store.SQLiteStore) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-image-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	provider := &imageRecordingProvider{execTestProvider: execTestProvider{
		response: execFinishResponse("image reply")}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a := &App{home: home, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, store: st,
		router: router, checker: policy.NewDefaultChecker()}
	return a, provider, st
}

func TestExecImageDeliversBytesToVisionModel(t *testing.T) {
	a, provider, _ := newExecImageTestApp(t)
	pngBytes, _ := writeTinyPNG(t)
	imagePath := filepath.Join(t.TempDir(), "diagram.png")
	if err := os.WriteFile(imagePath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	a.out = &out
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--image", imagePath, "--json", "Read the diagram and describe it"}); err != nil {
		t.Fatalf("exec with image failed: %v", err)
	}
	var result struct {
		Reply string `json:"reply"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse exec JSON: %v, raw: %s", err, out.String())
	}
	if result.Reply != "image reply" {
		t.Fatalf("unexpected reply: %+v", result)
	}
	digest := sha256.Sum256(pngBytes)
	found := false
	for _, part := range provider.imageParts() {
		if part.SHA256 == hex.EncodeToString(digest[:]) && bytes.Equal(part.Data, pngBytes) &&
			part.MediaType == "image/png" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the attached image bytes were never delivered to the vision model")
	}
}

func TestExecImageRejectsUnsupportedFormat(t *testing.T) {
	a, provider, _ := newExecImageTestApp(t)
	plain := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(plain, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--image", plain, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "unsupported format") {
		t.Fatalf("non-image attachment must fail with a clear format error, got: %v", err)
	}
}

func TestExecImageRequiresVisionCapability(t *testing.T) {
	// The recording provider does NOT implement DescribeVision, so the
	// machinery classifies the model as vision-unsupported; the recording
	// also turns "refused before any model call" into an enforced assertion.
	provider := &attachRecordingProvider{execTestProvider: execTestProvider{
		response: execFinishResponse("should never be reached")}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a, _, _ := newExecContinueTestApp(t)
	a.router = router
	pngBytes, _ := writeTinyPNG(t)
	imagePath := filepath.Join(t.TempDir(), "diagram.png")
	if err := os.WriteFile(imagePath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--image", imagePath, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "vision") {
		t.Fatalf("image without a vision-capable model must fail loudly, got: %v", err)
	}
	provider.mu.Lock()
	calls := len(provider.requests)
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("the vision gate must refuse before any model call, got %d", calls)
	}
}

func TestExecImageEarlyVisionCheck(t *testing.T) {
	// execTestProvider does not implement DescribeVision, so the router
	// classifies the model as vision-unsupported. The early check must
	// reject before any image is imported.
	provider := &execTestProvider{response: execFinishResponse("should not reach here")}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	a, _, st := newExecContinueTestApp(t)
	a.router = router

	pngBytes, _ := writeTinyPNG(t)
	imagePath := filepath.Join(t.TempDir(), "diagram.png")
	if err := os.WriteFile(imagePath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--image", imagePath, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "image capability") {
		t.Fatalf("non-vision model must fail at the early check, got: %v", err)
	}
	_ = st
}

func TestExecAttachRejectsNonRegularFiles(t *testing.T) {
	a, provider, _ := newExecContinueTestApp(t)

	// A directory is not a regular file.
	dir := t.TempDir()
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", dir, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory must be rejected as non-regular, got: %v", err)
	}

	// A nonexistent path is also rejected (by os.Stat).
	err = a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--attach", filepath.Join(dir, "missing.txt"), "Any task"})
	if err == nil || !strings.Contains(err.Error(), "missing.txt") {
		t.Fatalf("missing file must fail with the path named, got: %v", err)
	}
}

func TestExecImageRejectsNonRegularFiles(t *testing.T) {
	a, provider, _ := newExecImageTestApp(t)

	// A directory is not a regular file.
	dir := t.TempDir()
	err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--image", dir, "Any task"})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory must be rejected as non-regular, got: %v", err)
	}
}

func TestExecStreamCompletesGracefully(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "exec-stream.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SaveWorkspace(t.Context(), store.WorkspaceRecord{
		ID:        "exec-ws",
		Name:      "exec-ws",
		RootPath:  t.TempDir(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	encoded, err := json.Marshal(domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionFinish,
		Message: "Streamed task reply", Summary: "Done"})
	if err != nil {
		t.Fatal(err)
	}
	provider := &execTestProvider{response: string(encoded)}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)

	var out, errOut bytes.Buffer
	a := &App{home: home, out: &out, errOut: &errOut, store: st, router: router,
		checker: policy.NewDefaultChecker()}

	// A successful streamed invocation must exit nil (the pre-fix flow
	// surfaced the driver's own stop as a stream failure) and deliver the
	// reply on stderr while stdout carries the event stream ending in a
	// completed record.
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model",
		"--stream", "Any task"}); err != nil {
		t.Fatalf("streamed exec failed: %v", err)
	}
	if !strings.Contains(errOut.String(), "Streamed task reply") {
		t.Fatalf("reply missing from stderr: %s", errOut.String())
	}
	end := streamEndRecord(t, out.Bytes())
	if end["reason"] != "completed" || end["has_more"] != false ||
		end["status"] != string(domain.RunRunning) {
		t.Fatalf("stream end record drifted: %#v", end)
	}
}

func streamEndRecord(t *testing.T, output []byte) map[string]any {
	t.Helper()
	var end map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("stream line is not JSON: %v (%q)", err, line)
		}
		if record["kind"] == "stream.end" {
			end = record
		}
	}
	if end == nil {
		t.Fatalf("stream.end record missing from output: %s", string(output))
	}
	return end
}

func TestExecStreamContinueKeepsInputsAndOutputSink(t *testing.T) {
	a, provider, st := newExecContinueTestApp(t)
	var first, streamed, reply bytes.Buffer
	a.out = &first
	if err := a.execCommand(t.Context(), []string{
		"--workspace", "exec-ws", "--route", provider.Name() + "/model", "--json", "First task"}); err != nil {
		t.Fatal(err)
	}
	var created struct {
		ThreadID string `json:"thread_id"`
		RunID    string `json:"run_id"`
	}
	if err := json.Unmarshal(first.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunService(st).Cancel(t.Context(), created.RunID); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "notes.txt")
	const notes = "Only the decoder test fails on the provided fixture."
	if err := os.WriteFile(input, []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "reply.txt")
	provider.response = execFinishResponse("Streamed successor reply")
	a.out, a.errOut = &streamed, &reply
	if err := a.execCommand(t.Context(), []string{
		"--continue", created.ThreadID, "--stream", "--attach", input,
		"--instructions", "Report the decoder result.", "--output-last-message", output, "Second task"}); err != nil {
		t.Fatal(err)
	}
	end := streamEndRecord(t, streamed.Bytes())
	if end["run_id"] == created.RunID || end["reason"] != "completed" {
		t.Fatalf("stream followed the old Run instead of the successor: %#v", end)
	}
	written, err := os.ReadFile(output)
	if err != nil || string(written) != "Streamed successor reply" || !strings.Contains(reply.String(), "Streamed successor reply") {
		t.Fatalf("reply sinks drifted: file=%q stderr=%q error=%v", written, reply.String(), err)
	}
	if !strings.Contains(provider.deliveredText(), notes) || !strings.Contains(provider.deliveredText(), "Report the decoder result.") {
		t.Fatal("stream mode dropped the attached file or instructions")
	}
}

func TestExecImageRejectsSurroundingWhitespace(t *testing.T) {
	a, _, _ := newExecImageTestApp(t)
	data, _ := writeTinyPNG(t)
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, requested := range []string{" " + path, path + " ", "\t" + path} {
		if _, err := a.importExecImages(t.Context(), "exec-ws", []string{requested}); err == nil || !strings.Contains(err.Error(), "surrounding whitespace") {
			t.Fatalf("ambiguous image path %q was not rejected: %v", requested, err)
		}
	}
}

// Argument errors must share the usage-error exit contract (2) instead of
// surfacing as internal failures (1), matching every other command's
// classification.
func TestExecArgumentErrorsAreUsageClassified(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	_, stderr, code := executeTestCommand(t, "exec", "--workspace", "exec-ws",
		"--stream", "--json", "hi")
	if code != 2 || !strings.Contains(stderr, "--stream and --json cannot be combined") {
		t.Fatalf("--stream with --json must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
	_, stderr, code = executeTestCommand(t, "exec", "--workspace", "exec-ws",
		"--output-last-message", " padded ", "hi")
	if code != 2 || !strings.Contains(stderr, "surrounding whitespace") {
		t.Fatalf("padded --output-last-message must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
	_, stderr, code = executeTestCommand(t, "exec", "prompt without workspace")
	if code != 2 || !strings.Contains(stderr, "usage: universal-code exec --workspace") {
		t.Fatalf("missing --workspace must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
}

// Attachment and image input validation is operator input, not an internal
// failure: every rejected path surfaces as a usage error (exit 2), while a
// genuinely missing file keeps its not-found classification (exit 3).
func TestExecAttachInputValidationExitCodes(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	if _, stderr, code := executeTestCommand(t, "workspace", "init", "attach-ws"); code != 0 {
		t.Fatalf("workspace init failed: %s", stderr)
	}
	_, stderr, code := executeTestCommand(t, "exec", "--workspace", "attach-ws",
		"--attach", ".", "hi")
	if code != 2 || !strings.Contains(stderr, "not a regular file") {
		t.Fatalf("directory attachment must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
	_, stderr, code = executeTestCommand(t, "exec", "--workspace", "attach-ws",
		"--attach", "Z:/definitely-missing.bin", "hi")
	if code != 3 || !strings.Contains(stderr, "--attach") {
		t.Fatalf("missing attachment must stay not-found with exit 3: stderr=%q code=%d", stderr, code)
	}
	five := strings.Repeat("x", 1)
	_, stderr, code = executeTestCommand(t, "exec", "--workspace", "attach-ws",
		"--attach", five, "--attach", five, "--attach", five, "--attach", five, "--attach", five, "hi")
	if code != 2 || !strings.Contains(stderr, "at most 4 attachments") {
		t.Fatalf("attachment cap must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
	big := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(big, make([]byte, fileattachment.MaxBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = executeTestCommand(t, "exec", "--workspace", "attach-ws", "--attach", big, "hi")
	if code != 2 || !strings.Contains(stderr, "file exceeds") {
		t.Fatalf("oversized attachment must be a usage error with exit 2: stderr=%q code=%d", stderr, code)
	}
}
