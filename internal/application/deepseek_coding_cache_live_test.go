package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectconfig"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type officialDeepSeekCacheTransport struct{ http.RoundTripper }

func (p officialDeepSeekCacheTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodPost || r.URL.Scheme != "https" || r.URL.Host != "api.deepseek.com" ||
		r.URL.Path != "/anthropic/v1/messages" || r.URL.RawQuery != "" {
		return nil, errors.New("the coding acceptance uses only official DeepSeek Messages")
	}
	return p.RoundTripper.RoundTrip(r)
}

type verifiedCSVTests struct {
	*application.CommandRuntimeService
	root   string
	oracle map[string]string
}

func (v verifiedCSVTests) ExecuteCommandRuntime(ctx context.Context, scope toolgateway.CommandRuntimeContext,
	input toolgateway.CommandRuntimeInput,
) (toolgateway.CommandRuntimeExecutionResult, error) {
	if !scope.ProjectTest || input.Action != toolgateway.CommandRuntimeActionRun {
		return toolgateway.CommandRuntimeExecutionResult{}, errors.New("acceptance permits only the registered foreground test")
	}
	if err := v.checkSources(); err != nil {
		return toolgateway.CommandRuntimeExecutionResult{}, err
	}
	return v.CommandRuntimeService.ExecuteCommandRuntime(ctx, scope, input)
}

func (v verifiedCSVTests) checkSources() error {
	files, err := os.ReadDir(v.root)
	if err != nil {
		return err
	}
	if len(files) != len(v.oracle) {
		return errors.New("unexpected files in the CSV fixture")
	}
	for name, expected := range v.oracle {
		data, err := os.ReadFile(filepath.Join(v.root, name))
		if err != nil || string(data) != expected {
			return fmt.Errorf("CSV fixture differs from verified Go source: %s", name)
		}
	}
	return nil
}

func seedCSVCacheFixture(t *testing.T, root string) map[string]string {
	t.Helper()
	goRoot := runtime.GOROOT()
	csv := filepath.Join(goRoot, "src", "encoding", "csv")
	oracle := map[string]string{"go.mod": "module example.invalid/csvfixture\n\ngo 1.23\n"}
	for _, name := range []string{"reader.go", "reader_test.go", "writer.go", "writer_test.go", "LICENSE"} {
		from := filepath.Join(csv, name)
		if name == "LICENSE" {
			from = filepath.Join(goRoot, name)
		}
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		oracle[name] = string(data)
	}
	for name, content := range oracle {
		if name == "writer.go" {
			// Invert only the terminal record separator. The original package
			// tests distinguish this from newline handling inside quoted fields.
			original := "var err error\n\tif w.UseCRLF {"
			if strings.Count(content, original) != 1 {
				t.Fatal("Go CSV fixture changed")
			}
			content = strings.Replace(content, original, "var err error\n\tif !w.UseCRLF {", 1)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return oracle
}

func TestLiveDeepSeekCodingCache(t *testing.T) {
	parent := os.Getenv("UC_DEEPSEEK_CACHE_LIVE_DIR")
	if parent == "" {
		t.Skip("set UC_DEEPSEEK_CACHE_LIVE_DIR to use the configured official DeepSeek account")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	evidence, err := os.MkdirTemp(parent, "csv-cache-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DeepSeek acceptance evidence: %s", evidence)
	root := filepath.Join(evidence, "workspace")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	oracle := seedCSVCacheFixture(t, root)
	transport := http.DefaultTransport
	http.DefaultTransport = officialDeepSeekCacheTransport{transport}
	t.Cleanup(func() { http.DefaultTransport = transport })
	ref := llm.ModelRef{Provider: "deepseek", Model: modelregistry.DefaultDeepSeekModel}
	router, trace := qualityLiveRouter(t, ctx, evidence, ref, nil)
	state := openHistoryRecallStore(t, filepath.Join(t.TempDir(), "thread.db"))
	defer state.Close()

	budget := domain.Budget{MaxTurns: 8, MaxTokens: 800000, MaxToolCalls: 24}
	project, rejections, err := projectconfig.ResolveWorkspace(ctx, root, domain.ProfileCode, budget, toolgateway.TypedActionIDs())
	if err != nil || len(rejections) != 0 {
		t.Fatalf("register CSV test: %v %v", rejections, err)
	}
	const workspaceID = "workspace-csv-cache-acceptance"
	if err := state.SaveWorkspace(ctx, store.WorkspaceRecord{ID: workspaceID, Name: "CSV record separators", RootPath: root, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(state).Create(ctx, application.CreateRunRequest{
		Goal: "Maintain the isolated CSV package's record terminator with its original Go tests.", Profile: "code", Surface: "code",
		Phase: "deliver", Interactive: true, WorkspaceID: workspaceID, ModelRoute: ref.Provider + "/" + ref.Model,
		Budget: budget, ProjectConfig: project, NetworkMode: "disabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunExecutionProfileService(state).Change(ctx, application.ChangeRunExecutionProfileRequest{
		RunID: run.ID, Profile: "local", RequestedBy: "operator", OperationKey: "csv-acceptance-profile",
	}); err != nil {
		t.Fatal(err)
	}
	caps := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
		RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	threadID := domain.InitialThreadID(run.ID)
	if _, err := application.NewThreadExecutionPermissionService(state, caps).Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadID, Mode: "full", ConfirmFull: true, RequestedBy: "operator", OperationKey: "csv-acceptance-permission",
	}); err != nil {
		t.Fatal(err)
	}
	manager, err := runner.NewPlatformCommandRuntimeManager(state, "csv-cache-acceptance")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), 6*time.Second)
		defer stop()
		if err := manager.Shutdown(shutdown); err != nil {
			t.Error(err)
		}
	}()
	commands, err := application.NewCommandRuntimeService(state, manager, caps)
	if err != nil {
		t.Fatal(err)
	}
	verified := verifiedCSVTests{commands, root, oracle}
	handoff := application.NewRunExecutionHandoffService(state, router, policy.NewDefaultChecker()).
		WithExecutionPermissionCapabilities(caps).WithCommandRuntime(verified)
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(state, application.NewRunLifecycleControlService(state), handoff, caps)
	cases := []struct{ name, input string }{
		{"warmup", "Review CSV read/write compatibility for CRLF, quoted newlines, and blank records. Use workspace_read to read reader.go, reader_test.go, writer.go and writer_test.go once (read independent files together, using their full contents). Give a short technical summary. Do not edit or run anything yet."},
		{"repair", "Fix the record terminator regression in writer.go. First read writer.go lines 113–121 to verify the current code. Make one exact patch to the terminal UseCRLF condition. Keep quoted-field handling and every other file unchanged. Then run the registered project tests with run_tests, target '.', timeout_milliseconds 25000 and action 'run'. Report the actual result briefly."},
		{"followup", "Read no files and run nothing new. In the final reply, name the changed file, both record terminators (LF and CRLF), and whether tests passed. Base it on the actual repair and test result."},
	}
	for n, item := range cases {
		trace.mark(item.name, n+1, "")
		result, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{
			Version: domain.ThreadMessageProtocolVersion, ThreadID: threadID, Content: item.input,
			RequestedBy: "operator", OperationKey: "csv-cache-" + item.name,
		})
		if err != nil || result.Execution == nil || !result.ModelCalled {
			t.Fatalf("%s did not complete a real Thread turn: %v", item.name, err)
		}
	}
	writeCSVCacheUsage(t, state, run.ID, evidence)
	if err := verified.checkSources(); err != nil {
		t.Fatal(err)
	}
	rounds, err := state.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 40)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(rounds) // The Store lists most recent rounds first.
	var read, edit, test bool
	for _, round := range rounds {
		if round.Turn > 2 {
			t.Fatal("the follow-up ran new tools")
		}
		for _, call := range round.Calls {
			if round.Turn != 2 || call.Status != domain.SupervisorToolCompleted {
				continue
			}
			switch call.ToolName {
			case "workspace_read":
				read = true
			case "workspace_change":
				edit = edit || read
			case "run_tests":
				test = test || edit
			}
		}
	}
	if !test {
		t.Fatal("the measured turn must read code, edit it and run tests in that order")
	}
	jobs, err := state.ListCommandRuntimeJobs(ctx, runner.CommandRuntimeListFilter{RunID: run.ID, Limit: 10})
	if err != nil || len(jobs) != 1 || jobs[0].ExitCode == nil || *jobs[0].ExitCode != 0 || !jobs[0].TreeReaped {
		t.Fatalf("expected one passing foreground project test, got %d jobs, error %v", len(jobs), err)
	}
	history, err := state.ListThreadMessagesPage(ctx, threadID, false, 0, 40)
	if err != nil || len(history) == 0 {
		t.Fatal("the original chat has no saved follow-up")
	}
	last := history[len(history)-1].Content
	if !csvCacheFollowupReportsResult(last) {
		t.Fatalf("follow-up did not report the actual change and passing test: %q", last)
	}
}

var csvCacheRecordTerminators = regexp.MustCompile("\\b(?:lf|crlf)\\b")

func csvCacheFollowupReportsResult(reply string) bool {
	reply = strings.ToLower(reply)
	terminators := csvCacheRecordTerminators.FindAllString(reply, -1)
	return strings.Contains(reply, "writer.go") && strings.Contains(reply, "pass") &&
		slices.Contains(terminators, "lf") && slices.Contains(terminators, "crlf")
}

func TestCSVCacheFollowupRequiresBothRecordTerminators(t *testing.T) {
	if csvCacheFollowupReportsResult("writer.go now uses CRLF; tests passed.") {
		t.Fatal("CRLF also satisfied the LF requirement")
	}
	if !csvCacheFollowupReportsResult("writer.go uses LF by default or CRLF with UseCRLF. Tests passed.") {
		t.Fatal("the reply named both record terminators and the result")
	}
}

func writeCSVCacheUsage(t *testing.T, state *store.SQLiteStore, runID, evidence string) {
	t.Helper()
	records, err := state.ListRunEvents(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	type receipt struct {
		Turn      int       `json:"turn"`
		ToolRound int       `json:"tool_round"`
		Model     string    `json:"model"`
		Purpose   string    `json:"purpose"`
		Kind      string    `json:"event"`
		Usage     llm.Usage `json:"usage"`
	}
	var rows []receipt
	var hotInput, hotHits int
	for _, event := range records {
		if event.Type != events.ModelCompletedEvent && event.Type != events.ModelFailedEvent {
			continue
		}
		var row receipt
		if json.Unmarshal([]byte(event.PayloadJSON), &row) != nil || row.Purpose != "" {
			continue
		}
		if row.Model != modelregistry.DefaultDeepSeekModel || !row.Usage.CacheUsageReported || row.Usage.InputTokens <= 0 {
			t.Fatal("model receipt lacks official DeepSeek cache usage")
		}
		row.Kind = event.Type
		rows = append(rows, row)
		if row.Turn >= 2 {
			hotInput += row.Usage.InputTokens
			hotHits += row.Usage.CacheReadTokens
		}
	}
	writeQualityArtifact(t, filepath.Join(evidence, "cache-usage.json"), rows)
	if hotInput == 0 {
		t.Fatal("no measured repair or follow-up requests")
	}
	t.Logf("hot cache: %d/%d (%.4f%%), %d primary requests including warmup", hotHits, hotInput, 100*float64(hotHits)/float64(hotInput), len(rows))
	if 100*hotHits <= 98*hotInput {
		t.Error("expected over 98% of measured input tokens to hit DeepSeek's cache")
	}
}
