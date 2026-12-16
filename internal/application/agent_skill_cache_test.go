package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentSkillCacheUsesOnlyPresentVerifiedBodies(t *testing.T) {
	item := skills.ContextItem{Name: "code", Version: "1.3.0", Content: "Use the target runtime.", SourceSHA256: strings.Repeat("a", 64), DeliveredSHA256: strings.Repeat("b", 64)}
	body, err := marshalEmbeddedRead(item)
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(toolgateway.SkillReadRequest{Name: item.Name, Version: item.Version, ContentSHA256: item.SourceSHA256})
	receipt, _ := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Status: "completed", Tool: "skill_read", Stdout: string(body)})
	now := time.Now().UTC()
	call := domain.SupervisorToolCall{Turn: 2, ToolName: "skill_read", CallID: "read", Status: domain.SupervisorToolCompleted, PayloadJSON: string(args), ResultJSON: string(receipt), CompletedAt: &now}
	restored := "current registry: " + item.Content
	binding, ok := embeddedReadBinding(item, []domain.SupervisorToolCall{call}, restored)
	if !ok {
		t.Fatal("missing current registry binding")
	}
	stale := call
	stale.ResultJSON = strings.Replace(stale.ResultJSON, item.Content, "untrusted body", 1)
	if _, ok := embeddedReadBinding(item, []domain.SupervisorToolCall{stale}, restored); ok {
		t.Fatal("stale stdout was treated as current")
	}
	guidance := supervisorSkillGuidance{embedded: []embeddedSkillBinding{binding}}
	t.Run("public continuation preserves policy and verified guidance", func(t *testing.T) {
		root := llm.Message{Role: "system", Content: "current policy and tool instructions"}
		previous := llm.Message{Role: "user", Content: restored}
		input := llm.Message{Role: "user", Content: "Continue the existing work"}
		selected := llm.Message{Role: "system", Content: "operator-selected skill"}
		var prefix []llm.Message
		for _, extra := range []bool{false, true} {
			messages := []llm.Message{root, selected, previous, input}
			if extra {
				messages = append(messages, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "workspace_list", ID: "check"}}},
					llm.Message{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: "check", Content: "ok"}}})
			}
			messages = append(messages, llm.Message{Role: "system", Content: restored})
			req := llm.ChatRequest{Metadata: map[string]string{"harness_transport": llm.HarnessTransportAnthropicMessages}, Messages: messages}
			for _, current := range []int{0, 2, 3} {
				active := guidance
				active.continuationTurn = current
				got, _ := active.fit(req, 3)
				if current <= 2 {
					if !reflect.DeepEqual(got.Messages, messages) {
						t.Fatal("changed unverified continuation or current read")
					}
					continue
				}
				if len(got.Messages) != len(messages) || !reflect.DeepEqual(got.Messages[:3], messages[:3]) ||
					got.Messages[3].Role != "user" || got.Messages[3].Content != restored || !reflect.DeepEqual(got.Messages[4:], messages[3:len(messages)-1]) {
					t.Fatal("lost registry text, changed history or moved a selected skill")
				}
				if extra && !reflect.DeepEqual(got.Messages[:len(prefix)], prefix) {
					t.Fatal("skill moved after a tool round")
				}
				prefix = got.Messages
				if messages[len(messages)-1].Role != "system" {
					t.Fatal("modified the shared request")
				}
			}
		}
	})
	pair := []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "skill_read", ID: "read", Arguments: args}}},
		{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: "read", Content: call.ResultJSON}}},
	}
	for _, tc := range []struct {
		name     string
		start    int
		protocol string
		messages []llm.Message
		bound    bool
	}{
		{"native pair", 0, llm.HarnessTransportAnthropicMessages, pair, true},
		{"history", 2, llm.HarnessTransportAnthropicMessages, pair, false},
		{"other transport", 0, "other", pair, false},
		{"omitted", 0, llm.HarnessTransportAnthropicMessages, nil, false},
		{"cropped", 0, llm.HarnessTransportAnthropicMessages, pair[1:], false},
		{"forged", 0, llm.HarnessTransportAnthropicMessages, []llm.Message{pair[0], {Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: "read", Content: stale.ResultJSON}}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			messages := append(append([]llm.Message{}, tc.messages...), llm.Message{Role: "system", Content: restored})
			req := llm.ChatRequest{Messages: messages, Metadata: map[string]string{"harness_transport": tc.protocol}}
			got, _ := guidance.fit(req, tc.start)
			note := got.Messages[len(got.Messages)-1]
			if tc.bound {
				if note.Role != "user" || !strings.Contains(note.Content, "Host verified embedded Skill") || strings.Contains(note.Content, item.Content) || !reflect.DeepEqual(got.Messages[:2], pair) {
					t.Fatal("body was duplicated or original result changed")
				}
			} else if !reflect.DeepEqual(got.Messages, messages) {
				t.Fatal("lost independently restored guidance")
			}
			if req.Messages[len(messages)-1].Content != restored {
				t.Fatal("modified prepared history")
			}
		})
	}
}
