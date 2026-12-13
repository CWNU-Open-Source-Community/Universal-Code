package application_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

const packagingSourceCommit = "b32826ddee106a6538e03b7cb0718b91e84bc2b6"
const packagingTask = "Audit the built-in skill packages in internal/skills/builtins. Find every manifest whose explicit_only is true. For each, read its referenced content_path and compare the actual file's total_bytes and content_sha256 with the manifest. In your final reply, report a JSON array with one object per package: name, heading (actual first Markdown heading without its # prefix), bytes (number), sha256_prefix (first 12 hex characters of its actual SHA-256), and match (boolean, true only when both checks match). Use file evidence. Batch independent reads where possible. Finish the turn when the audit is complete."

// The suite is opt-in and counts actual HTTP requests, including transport
// retries, across both arms and any test-process restarts using the same dir.
type packagingTransport struct {
	base     http.RoundTripper
	dir, arm string
}

// The comparison intercepts the provider request to select the arm's schemas.
// Its registered route must match the provider and model on real response chunks.
type packagingProvider struct {
	*scriptedToolProvider
	ref llm.ModelRef
}

func (p *packagingProvider) Name() string { return p.ref.Provider }

func (p *packagingProvider) ListModels(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: p.ref.Model, Provider: p.ref.Provider, Capabilities: []string{"chat", "tools"}}}, nil
}

func (p *packagingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Hostname() != "api.deepseek.com" {
		return nil, errors.New("live comparison requires the configured official DeepSeek endpoint")
	}
	for n := 1; n <= 12; n++ {
		path := filepath.Join(p.dir, fmt.Sprintf("wire-%02d.json", n))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		defer file.Close()
		start := time.Now()
		resp, err := p.base.RoundTrip(req)
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		writeErr := json.NewEncoder(file).Encode(map[string]any{"arm": p.arm, "http_status": status, "milliseconds_to_headers": time.Since(start).Milliseconds(), "at": start.UTC()})
		if writeErr != nil && err == nil {
			if resp != nil {
				resp.Body.Close()
			}
			return nil, writeErr
		}
		return resp, err
	}
	return nil, errors.New("the shared live comparison has reached its 12-request cap")
}

type packagedSkill struct {
	Name    string `json:"name"`
	Heading string `json:"heading"`
	Digest  string `json:"sha256_prefix"`
	Bytes   int    `json:"bytes"`
	Match   *bool  `json:"match"`
}

// Check committed Git blobs to avoid checkout newline conversions, generated
// files, editor state, and any material outside the public skill packages.
func copyPackagingSources(t *testing.T, dir string) []packagedSkill {
	t.Helper()
	cmd := exec.Command("git", "archive", "--format=zip", packagingSourceCommit, "internal/skills/builtins")
	cmd.Dir = filepath.Join("..", "..")
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(dir, source); err != nil {
		t.Fatal(err)
	}
	manifests, err := filepath.Glob(filepath.Join(dir, "internal", "skills", "builtins", "*", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected []packagedSkill
	for _, path := range manifests {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Name     string `json:"name"`
			Explicit bool   `json:"explicit_only"`
			Path     string `json:"content_path"`
			SHA      string `json:"content_sha256"`
			Bytes    int    `json:"content_bytes"`
		}
		if err = json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if !m.Explicit {
			continue
		}
		body, err := os.ReadFile(filepath.Join(filepath.Dir(path), m.Path))
		if err != nil {
			t.Fatal(err)
		}
		first, _, _ := strings.Cut(string(body), "\n")
		hash := fmt.Sprintf("%x", sha256.Sum256(body))
		match := m.SHA == hash && m.Bytes == len(body)
		expected = append(expected, packagedSkill{Name: m.Name, Heading: strings.TrimSpace(strings.TrimPrefix(first, "# ")), Digest: hash[:12], Bytes: len(body), Match: &match})
	}
	if len(expected) == 0 {
		t.Fatal("no explicit-only packages in the checked source")
	}
	return expected
}

func checkPackagingAnswer(answer string, expected []packagedSkill) error {
	start := strings.IndexByte(answer, '[')
	if start < 0 {
		return errors.New("missing package array")
	}
	var got []packagedSkill
	if err := json.NewDecoder(strings.NewReader(answer[start:])).Decode(&got); err != nil {
		return err
	}
	if len(got) != len(expected) {
		return fmt.Errorf("reported %d packages, expected %d", len(got), len(expected))
	}
	for _, want := range expected {
		if !slices.ContainsFunc(got, func(p packagedSkill) bool {
			return p.Name == want.Name && p.Heading == want.Heading && p.Digest == want.Digest &&
				p.Bytes == want.Bytes && p.Match != nil && *p.Match == *want.Match
		}) {
			return fmt.Errorf("incorrect or missing audit row for %s", want.Name)
		}
	}
	return nil
}

func TestLiveProgrammaticWorkspaceComparison(t *testing.T) {
	dir := os.Getenv("UC_PTC_LIVE_DIR")
	if dir == "" {
		t.Skip("set UC_PTC_LIVE_DIR to an evidence directory to use the configured DeepSeek account")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("UC_PTC_LIVE_DIR must be absolute")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	transport := &packagingTransport{base: http.DefaultTransport, dir: dir}
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = transport.base })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	live := configuredLiveCompactionRegistry(t, ctx).Router()
	ref := llm.ModelRef{Provider: "deepseek", Model: modelregistry.DefaultDeepSeekModel}
	for _, arm := range []string{"native", "programmatic"} {
		t.Run(arm, func(t *testing.T) {
			transport.arm = arm
			st := openHistoryRecallStore(t, filepath.Join(t.TempDir(), "comparison.db"))
			t.Cleanup(func() { _ = st.Close() })
			workspace := t.TempDir()
			expected := copyPackagingSources(t, workspace)
			const workspaceID = "workspace-package-audit"
			if err := st.SaveWorkspace(ctx, store.WorkspaceRecord{ID: workspaceID, Name: "Package audit", RootPath: workspace, CreatedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
				Goal: "Review the built-in skill packages using read-only tools.", WorkspaceID: workspaceID,
				Profile: "review", Surface: "code", Phase: "deliver", Interactive: true, ModelRoute: ref.Provider + "/" + ref.Model,
				Budget: domain.Budget{MaxTurns: 16, MaxToolCalls: int64(domain.MaxSupervisorToolRounds + 16)},
			})
			if err != nil {
				t.Fatal(err)
			}
			provider := &packagingProvider{scriptedToolProvider: &scriptedToolProvider{}, ref: ref}
			router := llm.NewRouter(ref)
			router.RegisterProvider(provider)
			turns := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st), application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()))
			var toolsUsed []string
			var input, output, cached, requests int
			var final string
			provider.respond = func(req llm.ChatRequest, _ int) (*llm.ChatResponse, error) {
				names := []string{"workspace_list", "workspace_glob", "workspace_read", "workspace_grep"}
				if arm == "programmatic" {
					names = []string{"run_code"}
				}
				req.Tools = slices.DeleteFunc(slices.Clone(req.Tools), func(spec llm.ToolSpec) bool { return !slices.Contains(names, spec.Name) })
				if requests == 0 && len(req.Tools) != len(names) {
					return nil, fmt.Errorf("advertised tools for %s: %v", arm, req.Tools)
				}
				requests++
				// The local harness prepared its request for the test adapter. Keep
				// the actual conversation and tool schemas and let the live router
				// select its own provider, model and credential binding.
				wire := llm.ChatRequest{Model: ref.Model, Messages: req.Messages, Tools: req.Tools,
					Temperature: 0, MaxTokens: req.MaxTokens, JSONMode: req.JSONMode, Metadata: req.Metadata}
				reply, err := live.ChatModelRef(ctx, ref, wire)
				if err != nil {
					t.Logf("live provider %s: %v", ref.Provider, err)
					return nil, err
				}
				input += reply.Usage.InputTokens
				output += reply.Usage.OutputTokens
				cached += reply.Usage.CacheReadTokens
				for _, call := range reply.ToolCalls {
					toolsUsed = append(toolsUsed, call.Name)
					if !slices.Contains(names, call.Name) {
						return nil, fmt.Errorf("model requested a tool outside the %s comparison: %s", arm, call.Name)
					}
				}
				if len(reply.ToolCalls) == 0 {
					final = reply.Text
				}
				return reply, nil
			}
			start := time.Now()
			_, turnErr := turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(run.ID), Content: packagingTask, OperationKey: "thread-packaging-integrity-audit", RequestedBy: "operator"})
			elapsed := time.Since(start)
			if messages, err := st.ListThreadMessagesPage(ctx, domain.InitialThreadID(run.ID), false, 0, 100); err == nil {
				for _, m := range messages {
					if m.Role == "assistant" && m.Content != "" {
						final = m.Content
					}
				}
			}
			requestedTool := "workspace_read"
			if arm == "programmatic" {
				requestedTool = "run_code"
			}
			used := false
			var receipts []map[string]any
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, domain.MaxSupervisorToolRounds)
			if err != nil {
				t.Fatal(err)
			}
			for _, round := range rounds {
				for _, call := range round.Calls {
					receipts = append(receipts, map[string]any{"tool": call.ToolName, "status": call.Status, "arguments": json.RawMessage(call.PayloadJSON), "result": json.RawMessage(call.ResultJSON)})
					if call.ToolName == requestedTool && call.Status == domain.SupervisorToolCompleted {
						used = true
					}
				}
			}
			answerErr := checkPackagingAnswer(final, expected)
			result := map[string]any{"arm": arm, "model": ref.Model, "source_commit": packagingSourceCommit, "prompt": packagingTask, "expected_from_git": expected, "provider_calls": requests, "tools": toolsUsed, "receipts": receipts, "input_tokens": input, "cache_read_tokens": cached, "output_tokens": output, "wall_milliseconds": elapsed.Milliseconds(), "answer": final, "answer_correct": answerErr == nil, "requested_tool_executed": used}
			if answerErr != nil {
				result["answer_error"] = answerErr.Error()
			}
			if turnErr != nil {
				result["turn_error"] = turnErr.Error()
				recorded, err := st.ListRunEvents(ctx, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				var failures []json.RawMessage
				for _, event := range recorded {
					if event.Type == events.ModelFailedEvent || event.Type == events.SupervisorRunFailedEvent {
						failures = append(failures, json.RawMessage(event.PayloadJSON))
					}
				}
				result["recorded_failures"] = failures
			}
			path := filepath.Join(dir, fmt.Sprintf("%s-%d.json", arm, start.UnixMilli()))
			raw, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: model calls=%d input=%d cached=%d output=%d elapsed=%v tools=%v; %s", arm, requests, input, cached, output, elapsed, toolsUsed, path)
			if turnErr != nil || answerErr != nil || !used {
				t.Fatalf("comparison incomplete: requested tool executed=%v answer=%v turn=%v", used, answerErr, turnErr)
			}
		})
	}
}
