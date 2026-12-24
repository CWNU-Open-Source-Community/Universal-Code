package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDeepSeekProviderRegistersFromEnvironmentAndUsesDefaults(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "test-deepseek-api-key")
	t.Setenv("DEEPSEEK_MODEL", "")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		defer request.Body.Close()
		requests.Add(1)
		if request.URL.Path != "/v1/messages" {
			t.Errorf("request path = %q, want /v1/messages", request.URL.Path)
		}
		if request.Header.Get("x-api-key") != "test-deepseek-api-key" {
			t.Error("DeepSeek API key header was not populated")
		}
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != defaultDeepSeekModel {
			t.Errorf("request model = %q, want %q", body.Model, defaultDeepSeekModel)
		}
		if !body.Stream || request.Header.Get("Accept") != "text/event-stream" {
			t.Error("DeepSeek diagnostic did not request a message stream")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			fmt.Sprintf(`{"type":"message_start","message":{"id":"msg-deepseek-test","type":"message","role":"assistant","model":%q,"content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`, body.Model),
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"provider healthy"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", event)
		}
	}))
	defer server.Close()
	t.Setenv("DEEPSEEK_BASE_URL", server.URL)

	listed, stderr, code := executeTestCommand(t, "provider", "list")
	if code != 0 || stderr != "" || !strings.Contains(listed, "deepseek") {
		t.Fatalf("DeepSeek provider was not listed: output=%q stderr=%q code=%d", listed, stderr, code)
	}
	output, stderr, code := executeTestCommand(t, "provider", "test", "deepseek/"+defaultDeepSeekModel)
	if code != 0 || stderr != "" || !strings.Contains(output, "provider: deepseek") ||
		!strings.Contains(output, "model: "+defaultDeepSeekModel) ||
		!strings.Contains(output, "status: reachable") ||
		!strings.Contains(output, "failure_reason: none") ||
		!strings.Contains(output, "response_content_returned: false") {
		t.Fatalf("unexpected DeepSeek test output=%q stderr=%q code=%d", output, stderr, code)
	}
	if strings.Contains(output, "provider healthy") || strings.Contains(output, "response:") {
		t.Fatal("Provider diagnostic exposed model response content")
	}
	if strings.Contains(output, "test-deepseek-api-key") || strings.Contains(stderr, "test-deepseek-api-key") {
		t.Fatal("DeepSeek API key leaked into CLI output")
	}
	if n := requests.Load(); n != 1 {
		t.Fatalf("DeepSeek diagnostic requests = %d, want 1", n)
	}
}

func TestProviderListProjectsUnconfiguredProvidersWithoutRegisteringThem(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	listed, stderr, code := executeTestCommand(t, "provider", "list")
	if code != 0 || stderr != "" {
		t.Fatalf("provider list failed: output=%q stderr=%q code=%d", listed, stderr, code)
	}
	if !strings.Contains(listed, "deepseek\tanthropic_compatible\tnot_configured") ||
		!strings.Contains(listed, "openai\topenai_compatible\tnot_configured") ||
		!strings.Contains(listed, "ollama\tollama\tnot_configured") {
		t.Fatalf("unconfigured Provider status was not projected: %q", listed)
	}
}

func TestModelListQueriesOnlySelectedProvider(t *testing.T) {
	completed, err := dispatchForOutput(t, "__complete", "model", "list", "--prov")
	if err != nil || completed != "--provider\n:4\n" {
		t.Fatalf("provider completion: %q %v", completed, err)
	}
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "synthetic-catalog-key")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("DEEPSEEK_BASE_URL", server.URL)
	out, stderr, code := executeTestCommand(t, "model", "list", "--provider", "mock")
	if code != 0 || stderr != "" || !strings.Contains(out, "mock/mock-code") || strings.Contains(out, " -> deepseek/") || requests.Load() != 0 {
		t.Fatalf("mock selection: code=%d out=%q stderr=%q requests=%d", code, out, stderr, requests.Load())
	}
	for _, args := range [][]string{{"--provider", "missing"}, {"--provider="}, {"unused"}} {
		cmd := append([]string{"model", "list"}, args...)
		if _, _, code := executeTestCommand(t, cmd...); code != 2 || requests.Load() != 0 {
			t.Fatalf("%v: code=%d requests=%d", cmd, code, requests.Load())
		}
	}
	for i, args := range [][]string{{"--provider", "deepseek"}, {}} {
		cmd := append([]string{"model", "list"}, args...)
		if out, _, code := executeTestCommand(t, cmd...); code == 0 || strings.Contains(out, "mock/mock-code") || requests.Load() != int32(i+1) {
			t.Fatalf("%v: code=%d requests=%d out=%q", cmd, code, requests.Load(), out)
		}
	}
}
