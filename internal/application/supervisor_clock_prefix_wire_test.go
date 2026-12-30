package application

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
)

type clockWireRuntime struct{}

func (clockWireRuntime) ResolveCredential(context.Context) (string, error) {
	return "clock-fixture", nil
}
func (clockWireRuntime) MapModel(model string) (string, error)           { return model, nil }
func (clockWireRuntime) Apply(string, http.Header, map[string]any) error { return nil }
func (clockWireRuntime) BindingDigest() string                           { return strings.Repeat("2", 64) }
func (clockWireRuntime) AllowsCredentialEndpoint(endpoint string) bool {
	return endpoint == llm.ChatGPTResponsesEndpoint
}

type clockWireTransport func(*http.Request) (*http.Response, error)

func (f clockWireTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSupervisorUTCRolloverPreservesSkillWirePrefix(t *testing.T) {
	for _, adapter := range []string{"ChatGPT", "DeepSeekMessages"} {
		for _, tool := range []string{"workspace_read", "web_search"} {
			t.Run(adapter+"/"+tool, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					const marker = "END-OF-STABLE-SKILL"
					assembly := skills.ContextAssembly{Items: []skills.ContextItem{{Name: "fixture", Version: "1", Content: strings.Repeat("Stable skill instructions.\n", 180) + marker}}}
					history := []session.Message{{Role: "user", Content: "Historical date: 1980-01-01."}}
					const current = "Continue the same task."
					var snapshot string
					var calls int
					client := &http.Client{Transport: clockWireTransport(func(r *http.Request) (*http.Response, error) {
						calls++
						var wire struct {
							System       string `json:"system"`
							Instructions string `json:"instructions"`
						}
						if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
							return nil, err
						}
						if adapter == "ChatGPT" {
							snapshot = wire.Instructions
						} else {
							snapshot = wire.System
						}
						// The request itself is what this fixture verifies; stop in the
						// transport instead of fabricating a provider completion.
						return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
					})}
					var provider llm.Provider
					var err error
					model := "gpt-fixture"
					if adapter == "ChatGPT" {
						provider, err = llm.NewChatGPTProvider(llm.ChatGPTProviderConfig{Name: "chatgpt-fixture", DefaultModel: model, Runtime: clockWireRuntime{}, HTTPClient: client})
					} else {
						model = "deepseek-v4-pro"
						provider, err = llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{Name: "deepseek-fixture", BaseURL: "https://api.deepseek.com/anthropic", APIKey: "clock-fixture", DefaultModel: model, HTTPClient: client})
					}
					if err != nil {
						t.Fatal(err)
					}
					capture := func() string {
						t.Helper()
						msgs, layout := supervisorMessagesWithLayout(history, current, contextmgr.Selection{}, assembly, skills.ExternalContextAssembly{}, domain.RunModeSnapshot{}, true)
						if layout.HistoryCount != 1 || msgs[layout.HistoryStart].Content != session.ProjectContextMessage(history[0]).Content || msgs[len(msgs)-1].Content != current {
							t.Fatal("history/input layout changed")
						}
						req := llm.ChatRequest{Model: model, MaxTokens: 64, Messages: msgs, Tools: []llm.ToolSpec{{Name: tool, Description: "fixture", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)}}}
						protocol := llm.HarnessTransportOpenAIResponses
						if adapter == "DeepSeekMessages" {
							protocol = llm.HarnessTransportAnthropicMessages
						}
						req.Metadata = map[string]string{"harness_transport": protocol}
						req = supervisorToolExposureRequest(req, supervisorToolExposureContext{}, layout.HistoryStart)
						snapshot = ""
						before := calls
						_, err := provider.Chat(t.Context(), req)
						if err == nil || calls != before+1 || snapshot == "" {
							t.Fatalf("missing captured provider request: calls %d -> %d err=%v", before, calls, err)
						}
						date := time.Now().UTC().Format(time.DateOnly)
						if !strings.Contains(snapshot, "Current date from the runtime clock (UTC): "+date) || strings.Contains(snapshot, history[0].Content) {
							t.Fatalf("missing current protected clock (%s), or history leaked into instructions", date)
						}
						if strings.Contains(snapshot, "Host calendar:") != (tool == "web_search") {
							t.Fatal("Web guidance did not track the actual tool")
						}
						return snapshot
					}
					beforeMidnight := time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour - time.Second)
					time.Sleep(time.Until(beforeMidnight))
					a := capture()
					time.Sleep(2 * time.Second)
					b := capture()
					n := 0
					for n < len(a) && n < len(b) && a[n] == b[n] {
						n++
					}
					end := strings.Index(a, marker) + len(marker)
					if strings.Count(a, marker) != 1 || strings.Count(b, marker) != 1 || a == b {
						t.Fatal("expected one intact skill and different runtime days")
					}
					t.Logf("unchanged protected prompt bytes=%d; skill ends at byte %d", n, end)
					if n < end {
						t.Errorf("changing only the UTC day invalidated the unchanged selected skill: %d shared bytes, skill ends at %d", n, end)
					}
				})
			})
		}
	}
}

func TestSupervisorClockPrecedesUntrustedSkillAndPreservesEmptyLayout(t *testing.T) {
	empty, _ := supervisorMessagesWithLayout(nil, "hello", contextmgr.Selection{}, skills.ContextAssembly{}, skills.ExternalContextAssembly{}, domain.RunModeSnapshot{}, true)
	if len(empty) != 3 || empty[1].Role != "system" || !strings.Contains(empty[1].Content, "\nCurrent date from the runtime clock") {
		t.Fatal("no-skill mode changed its existing message shape")
	}
	guidance := standardCodeSupervisorGuidancePrefix + " fixture"
	withGuidance, _ := supervisorMessagesWithLayout(nil, "hello", contextmgr.Selection{}, skills.ContextAssembly{}, skills.ExternalContextAssembly{}, domain.RunModeSnapshot{}, true, guidance)
	if len(withGuidance) != 4 || withGuidance[1].Content != empty[1].Content || withGuidance[2].Content != guidance {
		t.Fatal("adding standard code guidance changed the preexisting no-skill layout")
	}

	embedded := skills.ContextAssembly{Items: []skills.ContextItem{{Name: "fixture", Version: "1", Content: "host-embedded-guidance"}}}
	external := skills.ExternalContextAssembly{Items: []skills.ExternalContextItem{{Name: "external-fixture", Content: "external-fixture-content"}}}
	msgs, layout := supervisorMessagesWithLayout(nil, "hello", contextmgr.Selection{}, embedded, external, domain.RunModeSnapshot{}, true)
	clock, embeddedAt, externalAt := -1, -1, -1
	for i, m := range msgs {
		switch {
		case strings.Contains(m.Content, "Current date from the runtime clock"):
			if m.Role != "system" || clock != -1 {
				t.Fatal("clock duplicated or not protected")
			}
			clock = i
		case strings.Contains(m.Content, "host-embedded-guidance"):
			if m.Role != "system" {
				t.Fatal("embedded role changed")
			}
			embeddedAt = i
		case strings.Contains(m.Content, "external-fixture-content"):
			if m.Role != "user" {
				t.Fatal("external guidance was elevated")
			}
			externalAt = i
		}
	}
	if !(embeddedAt >= 0 && embeddedAt < clock && clock < externalAt && externalAt < layout.HistoryStart) {
		t.Fatalf("embedded=%d clock=%d external=%d history=%d", embeddedAt, clock, externalAt, layout.HistoryStart)
	}
}
