//go:build workbenchjourney

// workbenchjourney runs the production API and renderer against a disposable
// project and an offline model provider. It is only built by the browser journeys.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/app"
)

const (
	model     = "journey-model"
	childGoal = "Read notes.txt and report its exact proof after a second review turn."
)

// The native browser comparison overlays only main.go and browser.go on its
// historical checkout. Current-only scenarios register from their own files.
type journeyScenario struct {
	prompt   string
	prepare  func() error
	response func(string, []contentBlock, func(string, any) (contentBlock, error), func(any) (contentBlock, error)) (contentBlock, error)
}

var officeJourney *journeyScenario

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	uiDir := flag.String("ui-dir", "", "production web bundle directory")
	flag.Parse()
	if *uiDir == "" {
		return errors.New("--ui-dir is required")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// Playwright closes stdin on teardown, including on Windows where SIGTERM
	// would otherwise terminate the process before SQLite and temp files close.
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	temp, err := os.MkdirTemp("", "universal-code-journey-")
	if err != nil {
		return err
	}
	// The production browser profile requires a canonical temporary directory.
	temp, err = filepath.EvalSymlinks(temp)
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(temp); err != nil {
			fmt.Fprintln(os.Stderr, "remove journey directory:", err)
		}
	}()
	workspace := filepath.Join(temp, "journey-project")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		return err
	}
	for name, content := range map[string]string{
		"README.md": "# Journey project\n\nJOURNEY_FILE_PROOF_2026\n",
		"notes.txt": "JOURNEY_CHILD_PROOF_2026\nA child must read this file before reporting it.\n",
	} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(content), 0600); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"init", "--initial-branch=main"}, {"add", "README.md", "notes.txt"},
		{"-c", "user.name=Journey", "-c", "user.email=journey@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "Initial journey project"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = workspace
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("prepare journey project: %w: %s", err, output)
		}
	}
	provider := httptest.NewServer(http.HandlerFunc(serveModel))
	defer provider.Close()
	browserJourney := os.Getenv("WORKBENCH_JOURNEY_BROWSER") == "1"
	if browserJourney {
		site := newBrowserJourneySite()
		defer site.Close()
		browserJourneyURL = site.URL
	}
	readToken, controlToken := randomID(), randomID()
	providerTimeout := "10"
	if browserJourney {
		providerTimeout = "90"
	}
	if officeJourney != nil {
		if err := officeJourney.prepare(); err != nil {
			return err
		}
	}
	// Explicit empty credentials prevent inheriting a developer's paid providers.
	for name, value := range map[string]string{
		"UNIVERSAL_CODE_HOME":      filepath.Join(temp, "home"),
		"UNIVERSAL_CODE_API_TOKEN": readToken, "UNIVERSAL_CODE_API_CONTROL_TOKEN": controlToken,
		"MIMO_API_KEY": "", "DEEPSEEK_API_KEY": "", "UNIVERSAL_CODE_OPENAI_API_KEY": "",
		"UNIVERSAL_CODE_OLLAMA_BASE_URL": "", "UNIVERSAL_CODE_OLLAMA_MODEL": "",
		"UNIVERSAL_CODE_ANTHROPIC_API_KEY":  "offline-journey-provider",
		"UNIVERSAL_CODE_ANTHROPIC_BASE_URL": provider.URL, "UNIVERSAL_CODE_ANTHROPIC_MODEL": model,
		"UNIVERSAL_CODE_ANTHROPIC_TIMEOUT_SECONDS": providerTimeout,
		"UNIVERSAL_CODE_CODE_INTEL_CONFIG":         "", "UNIVERSAL_CODE_WEB_SEARCH_ENDPOINT": "",
	} {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	var qualification bytes.Buffer
	if app.ExecuteContext(ctx, []string{"provider", "qualify", "anthropic/" + model}, &qualification, os.Stderr) != 0 ||
		!strings.Contains(qualification.String(), "root_eligible: true") {
		return fmt.Errorf("journey provider qualification failed: %s", qualification.String())
	}
	for _, route := range []string{"code", "learn", "review"} {
		if app.ExecuteContext(ctx, []string{"model", "set", route, "anthropic/" + model}, io.Discard, os.Stderr) != 0 {
			return fmt.Errorf("set journey %s route", route)
		}
	}
	metadata, _ := json.Marshal(map[string]string{
		"workspace": workspace, "read_token": readToken, "control_token": controlToken,
		"temp_root": temp,
	})
	fmt.Printf("journey_metadata: %s\n", metadata)
	arguments := []string{"api", "serve", "--listen", "127.0.0.1:0", "--ui-dir", *uiDir,
		"--enable-workspace-import", "--enable-file-edit-proposals", "--enable-wake-worker"}
	if browserJourney {
		arguments = append(arguments, "--enable-permission-control", "--enable-danger-full-access")
	}
	if code := app.ExecuteContext(ctx, arguments, os.Stdout, os.Stderr); code != 0 {
		return fmt.Errorf("journey API exited %d", code)
	}
	return nil
}

func randomID() string {
	var value [24]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(value[:])
}

type modelRequest struct {
	MaxTokens    int `json:"max_tokens"`
	OutputConfig struct {
		Effort string `json:"effort"`
	} `json:"output_config"`
	System   json.RawMessage `json:"system"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
	Stream bool `json:"stream"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Input     any             `json:"input,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

func serveModel(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
			"id": model, "display_name": "Journey model", "context_window": 128000, "max_output_tokens": 19000,
		}}, "has_more": false})
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	var request modelRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The catalog does not advertise efforts. Like a strict upstream, only
	// disclose the enum when a request fails validation on that field.
	levels := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	if effort := request.OutputConfig.Effort; effort != "" && !slices.Contains(levels, effort) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
			"param": "output_config.effort", "supported_values": levels,
		}})
		return
	}
	block, err := nextResponse(request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "journey provider:", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if block.Type == "journey_browser_hold" || block.Type == "journey_stop_hold" {
		// Keep the actual run active so journeys can exercise production stopping,
		// including after completed browser tools have rendered their cards.
		// Global teardown cancels the request; the provider timeout is also bounded.
		<-r.Context().Done()
		return
	}
	stopReason := "end_turn"
	if block.Type == "tool_use" {
		stopReason = "tool_use"
	}
	message := map[string]any{"id": "msg_" + randomID(), "type": "message", "role": "assistant", "model": model,
		"content": []contentBlock{block}, "stop_reason": stopReason, "usage": map[string]int{"input_tokens": 16, "output_tokens": 16}}
	if !request.Stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(message)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	emit := func(value any) {
		data, _ := json.Marshal(value)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		w.(http.Flusher).Flush()
	}
	message["content"] = []any{}
	message["stop_reason"] = nil
	emit(map[string]any{"type": "message_start", "message": message})
	var start any = map[string]string{"type": "text", "text": ""}
	delta := map[string]string{"type": "text_delta", "text": block.Text}
	if block.Type == "tool_use" {
		encoded, _ := json.Marshal(block.Input)
		start = map[string]any{"type": "tool_use", "id": block.ID, "name": block.Name, "input": map[string]any{}}
		delta = map[string]string{"type": "input_json_delta", "partial_json": string(encoded)}
	}
	emit(map[string]any{"type": "content_block_start", "index": 0, "content_block": start})
	emit(map[string]any{"type": "content_block_delta", "index": 0, "delta": delta})
	emit(map[string]any{"type": "content_block_stop", "index": 0})
	emit(map[string]any{"type": "message_delta", "delta": map[string]string{"stop_reason": stopReason}, "usage": map[string]int{"output_tokens": 16}})
	emit(map[string]string{"type": "message_stop"})
}

var noncePattern = regexp.MustCompile(`nonce ([0-9a-f]{32})`)

func nextResponse(request modelRequest) (contentBlock, error) {
	all, _ := json.Marshal(request.Messages)
	history := string(all)
	var results []contentBlock
	for _, message := range request.Messages {
		var blocks []contentBlock
		if json.Unmarshal(message.Content, &blocks) != nil {
			continue
		}
		for _, block := range blocks {
			if block.Type == "tool_result" {
				results = append(results, block)
			}
		}
	}
	tool := func(name string, input any) (contentBlock, error) {
		for _, offered := range request.Tools {
			if offered.Name == name {
				return contentBlock{Type: "tool_use", ID: "tool_" + randomID(), Name: name, Input: input}, nil
			}
		}
		return contentBlock{}, fmt.Errorf("required journey tool %s was not advertised", name)
	}
	text := func(value any) (contentBlock, error) {
		data, _ := json.Marshal(value)
		return contentBlock{Type: "text", Text: string(data)}, nil
	}
	rootReply := func(message string) (contentBlock, error) {
		return text(map[string]string{"version": "root_lifecycle.v1", "action": "finish", "message": message, "summary": message})
	}
	if strings.Contains(string(request.System), "Create a compact handoff for continuing the same task.") {
		return text(map[string]string{"version": "generated_handoff.v1", "summary": "用户正在验证任务级固定要求和上下文压缩。保留已确认要求，继续检查压缩后的对话；尚未进行真实项目修改。"})
	}
	if nonce := noncePattern.FindStringSubmatch(history); len(nonce) == 2 {
		if len(results) == 0 {
			return tool("universal_code_harness_echo", map[string]string{"nonce": nonce[1]})
		}
		return text(map[string]string{"version": "model_harness_probe.v1", "status": "ok", "nonce": nonce[1]})
	}
	// Rich-text input serializes punctuation as Markdown. This ordinary text
	// fixture avoids escaped sentinels and returns a deterministic reply only.
	if strings.Contains(history, "Please confirm that the desktop compatibility check works") {
		return rootReply("The desktop compatibility check completed.")
	}
	if strings.Contains(history, "JOURNEY_EFFORT:") {
		return rootReply(fmt.Sprintf("Received effort %q and max_tokens %d.", request.OutputConfig.Effort, request.MaxTokens))
	}
	if strings.Contains(history, "JOURNEY_BROWSER:") {
		return nextBrowserJourneyResponse(request, results, tool, text)
	}
	if officeJourney != nil && strings.Contains(history, officeJourney.prompt) {
		return officeJourney.response(history, results, tool, text)
	}
	if strings.Contains(history, "JOURNEY_STOP:") {
		return contentBlock{Type: "journey_stop_hold"}, nil
	}
	if strings.Contains(history, "JOURNEY_CONTEXT:") {
		if strings.Contains(history, "JOURNEY_PIN_QUESTION_SHOWN") {
			return rootReply("已收到答复，继续验证本次任务上下文。")
		}
		if len(results) > 0 {
			return text(map[string]string{"version": "root_lifecycle.v1", "action": "wait", "message": "JOURNEY_PIN_QUESTION_SHOWN：请确认是否保留这项要求。", "reason": "等待用户选择固定要求"})
		}
		return tool("context_pin_propose", map[string]any{"version": "context_pin_proposal.v1", "text": "本次任务不得修改 billing.go；所有失败的验证必须如实报告。", "question": "这项限制是否需要在后续上下文压缩后继续保留？"})
	}
	read := func(path string) (contentBlock, error) {
		return tool("workspace_read", map[string]any{"version": "agent-code-tools.v1", "path": path, "start_line": 1, "end_line": 4})
	}
	observed := func(proof string) bool {
		for _, result := range results {
			if !result.IsError && strings.Contains(string(result.Content), proof) {
				return true
			}
		}
		return false
	}
	if strings.Contains(history, "JOURNEY_BROWSER_SETUP:") {
		if observed("JOURNEY_FILE_PROOF_2026") {
			return text(map[string]string{"version": "root_lifecycle.v1", "action": "wait", "message": "JOURNEY_BROWSER_SETUP_READY: 已读取项目文件，等待操作员确认浏览器访问。", "reason": "Operator will confirm browser access"})
		}
		return read("README.md")
	}
	if strings.Contains(history, "请交付发布核对清单和变更记录") {
		if len(results) > 0 {
			if !observed("发布核对清单.md") || !observed("变更记录.csv") {
				return contentBlock{}, errors.New("present did not return the two requested files")
			}
			return rootReply("发布核对清单和变更记录已交付。")
		}
		return tool("present", map[string]any{"paths": []string{"发布核对清单.md", "变更记录.csv"}})
	}
	if strings.Contains(history, "请从明天上午九点起，每天汇总未完成的发布待办") {
		if len(results) > 0 {
			if !observed("paused") {
				return contentBlock{}, errors.New("schedule_task did not return a paused schedule")
			}
			return rootReply("已准备连续三天的发布待办汇总。请在自动化中确认首次执行时间。")
		}
		zone, err := time.LoadLocation("Asia/Hong_Kong")
		if err != nil {
			return contentBlock{}, err
		}
		tomorrow := time.Now().In(zone).AddDate(0, 0, 1)
		first := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 0, 0, 0, zone)
		return tool("schedule_task", map[string]any{"action": "create", "at": first.Format(time.RFC3339), "timezone": zone.String(),
			"interval_seconds": 86400, "max_runs": 3, "prompt": "汇总尚未完成的发布待办，列出负责人和当前阻塞。"})
	}
	if strings.Contains(string(request.System), "specialist_lifecycle.v1") {
		if !strings.Contains(history, childGoal) {
			return contentBlock{}, errors.New("the admitted child did not receive its assigned goal")
		}
		if strings.Contains(history, "Journey child read complete") {
			return text(map[string]any{"version": "specialist_lifecycle.v1", "action": "finish", "message": "Journey child finished",
				"report": map[string]any{"version": "agent_completion.v1", "outcome": "succeeded", "summary": "JOURNEY_CHILD_PROOF_2026", "work_item_ids": []string{}, "note_ids": []string{}}})
		}
		if observed("JOURNEY_CHILD_PROOF_2026") {
			return text(map[string]string{"version": "specialist_lifecycle.v1", "action": "continue", "message": "Journey child read complete: JOURNEY_CHILD_PROOF_2026"})
		}
		return read("notes.txt")
	}
	if strings.Contains(history, "[Authorized child completion notification]") && strings.Contains(history, "JOURNEY_CHILD_PROOF_2026") {
		return rootReply("Child completed; main conversation summary: JOURNEY_CHILD_PROOF_2026")
	}
	if strings.Contains(history, "JOURNEY_CHILD:") {
		if len(results) > 0 {
			return rootReply("Journey child proposed. Approve the child task and run it continuously.")
		}
		return tool("child_task_propose", map[string]any{"version": "child_task_proposal.v1", "tasks": []map[string]any{{
			"title": "Journey child", "goal": childGoal, "skills": []string{"model.chat"},
			"surface_hint": "core", "turn_limit": 4, "token_limit": 4096, "timeout_millis": 60000,
			"allowed_read_paths": []string{"notes.txt"}, "tool_call_limit": 1,
		}}})
	}
	if strings.Contains(history, "JOURNEY_READ:") {
		if observed("JOURNEY_FILE_PROOF_2026") {
			return rootReply("Read README.md: JOURNEY_FILE_PROOF_2026")
		}
		return read("README.md")
	}
	return contentBlock{}, errors.New("unexpected model request outside the supported workbench journeys")
}
