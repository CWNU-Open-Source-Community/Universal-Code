package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const DefaultMockModel = "mock-universal-code"

type MockProvider struct{}

func NewMockProvider() MockProvider {
	return MockProvider{}
}

func (MockProvider) Name() string {
	return "mock"
}

func (MockProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	return []ModelInfo{
		{ID: DefaultMockModel, DisplayName: "Mock Universal-Code", Provider: "mock", Capabilities: []string{"chat", "tools", "json"}},
		{ID: "mock-fast", DisplayName: "Mock Fast", Provider: "mock", Capabilities: []string{"chat"}},
		{ID: "mock-code", DisplayName: "Mock Code", Provider: "mock", Capabilities: []string{"chat", "code"}},
	}, nil
}

func (MockProvider) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	model := req.Model
	if model == "" {
		model = DefaultMockModel
	}
	last := lastUserMessage(req.Messages)
	text := fmt.Sprintf("mock plan [%s]: inspect workspace context, keep actions scoped, produce a safe artifact for %q", model, last)
	if req.JSONMode {
		switch req.Metadata["response_schema"] {
		case "root_lifecycle.v1":
			encoded, _ := json.Marshal(map[string]string{
				"version": "root_lifecycle.v1",
				"action":  "continue",
				"message": text,
			})
			text = string(encoded)
		case "specialist_lifecycle.v1":
			encoded, _ := json.Marshal(map[string]string{
				"version": "specialist_lifecycle.v1",
				"action":  "continue",
				"message": text,
			})
			text = string(encoded)
		case "readonly_fanout_report.v1":
			findings := []map[string]any{}
			var payload struct {
				Files []struct {
					Path string `json:"path"`
				} `json:"files"`
			}
			if json.Unmarshal([]byte(last), &payload) == nil && len(payload.Files) > 0 &&
				strings.TrimSpace(payload.Files[0].Path) != "" {
				findings = append(findings, map[string]any{
					"severity": "info", "category": "mock",
					"title":  "Mock review observation",
					"detail": "Deterministic mock finding for workflow verification.",
					"path":   payload.Files[0].Path, "line_start": 1, "line_end": 1,
					"confidence": 100,
				})
			}
			encoded, _ := json.Marshal(map[string]any{
				"version":  "readonly_fanout_report.v1",
				"summary":  "Mock read-only audit completed for the assigned shard.",
				"findings": findings,
			})
			text = string(encoded)
		}
	}
	raw, _ := json.Marshal(map[string]string{"provider": "mock", "model": model, "last_user": last})
	return &ChatResponse{
		Text:     text,
		Raw:      raw,
		Model:    model,
		Provider: "mock",
		Usage: Usage{
			InputTokens:  len(strings.Fields(last)),
			OutputTokens: len(strings.Fields(text)),
			TotalTokens:  len(strings.Fields(last)) + len(strings.Fields(text)),
		},
	}, nil
}

func (m MockProvider) StreamChat(ctx context.Context, req ChatRequest) (<-chan ChatChunk, error) {
	resp, err := m.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan ChatChunk, 2)
	events := newProviderStreamEvents(resp.Provider, resp.Model, "mock-response",
		StreamGranularityComplete)
	ch <- ChatChunk{Text: resp.Text, Events: []StreamEvent{
		events.start(),
		events.emit(StreamEvent{Type: StreamOutputItemStarted, ItemID: "message",
			ItemType: StreamItemMessage, ItemStatus: StreamItemInProgress}),
		events.emit(StreamEvent{Type: StreamTextDelta, ItemID: "message",
			ItemType: StreamItemMessage, ItemStatus: StreamItemInProgress, TextDelta: resp.Text}),
	}}
	usage := resp.Usage
	final := FinalChatChunk(resp)
	final.Events = []StreamEvent{
		events.emit(StreamEvent{Type: StreamOutputItemCompleted, ItemID: "message",
			ItemType: StreamItemMessage, ItemStatus: StreamItemCompleted}),
		events.terminalEvent(OutcomeSuccess, &usage),
	}
	ch <- final
	close(ch)
	return ch, nil
}

func (MockProvider) SupportsTools(model string) bool {
	return model == "" || model == DefaultMockModel
}

func (MockProvider) SupportsVision(model string) bool {
	return false
}

func (MockProvider) SupportsJSONMode(model string) bool {
	return model == "" || strings.Contains(model, "mock")
}

func (MockProvider) DescribeModelHarness(model string) ModelHarness {
	return ModelHarness{
		ProtocolVersion:     ModelHarnessProtocolVersion,
		TransportProtocol:   HarnessTransportMock,
		ToolStrategy:        HarnessToolStrategyNative,
		JSONStrategy:        HarnessJSONStrategyNative,
		QualificationStatus: HarnessQualificationTrusted,
		ToolCallsQualified:  true, ToolResultsQualified: true,
		StrictJSONQualified: true, StreamingQualified: true,
		BindingDigest: harnessBindingDigest("mock", model, HarnessTransportMock),
	}
}

func lastUserMessage(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	if len(messages) == 0 {
		return ""
	}
	return messages[len(messages)-1].Content
}
