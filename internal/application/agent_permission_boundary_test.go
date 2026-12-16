package application_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// The selection races a real request, so the first proposal is stale but no
// effect has started. It must never inherit the user's new permission.
func TestAgentLoopLivePermissionSwitch(t *testing.T) {
	for _, target := range []domain.RunExecutionPermissionMode{domain.RunExecutionPermissionAuto, domain.RunExecutionPermissionAsk} {
		t.Run(string(target), func(t *testing.T) {
			ctx := t.Context()
			st, err := store.Open(filepath.Join(t.TempDir(), "boundary.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			run := newStartedRunForProvider(t, st, "tool-loop", domain.Budget{MaxTurns: 4, MaxToolCalls: 8})
			service := application.NewThreadExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{})
			set := func(mode domain.RunExecutionPermissionMode) (domain.ThreadExecutionPermissionCurrentRunEffect, error) {
				selection, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
					ThreadID: domain.InitialThreadID(run.ID), Mode: string(mode), OperationKey: "live-switch-during-model-" + string(mode),
					RequestedBy: "permission_test", Reason: "change permissions during an active conversation",
				})
				return selection.CurrentRunEffect, err
			}
			initial := domain.RunExecutionPermissionAsk
			if target == domain.RunExecutionPermissionAsk {
				initial = domain.RunExecutionPermissionAuto
				if effect, err := set(initial); err != nil || !effect.AppliesToCurrentRun() {
					t.Fatalf("initial effect %s: %v", effect, err)
				}
			}
			provider := &scriptedToolProvider{}
			provider.respond = func(request llm.ChatRequest, i int) (*llm.ChatResponse, error) {
				mode := request.Metadata["execution_permission_mode"]
				if i == 0 {
					if mode != string(initial) {
						return nil, fmt.Errorf("initial mode %q", mode)
					}
					effect, err := set(target)
					if err != nil {
						return nil, err
					}
					if target == domain.RunExecutionPermissionAuto && effect != domain.ThreadExecutionPermissionDeferred {
						return nil, fmt.Errorf("unexpected in-flight escalation %s", effect)
					}
					if target == domain.RunExecutionPermissionAsk && !effect.AppliesToCurrentRun() {
						return nil, fmt.Errorf("delayed restriction %s", effect)
					}
					return toolResponse("old", "work_item_create", `{"title":"Stale","priority":"high"}`), nil
				}
				if mode != string(target) {
					return nil, fmt.Errorf("stale permission in request %d: %q", i, mode)
				}
				if i == 1 {
					raw, _ := json.Marshal(request.Messages)
					if !strings.Contains(string(raw), "operator changed permissions") {
						return nil, fmt.Errorf("missing permission feedback")
					}
					return toolResponse("fresh", "work_item_create", `{"title":"New","priority":"high"}`), nil
				}
				if i != 2 || !hasToolResult(request, "work_item") {
					return nil, fmt.Errorf("unexpected request %d", i)
				}
				return textResponse(rootActionResponse(domain.RootActionContinue, "done", "", "")), nil
			}
			result, err := newToolLoopSupervisor(st, provider).Step(ctx, run.ID)
			if err != nil || result.Status != application.LifecycleTurnCompleted || result.ToolCalls != 1 || result.ModelAttempts != 3 {
				t.Fatalf("mode switch interrupted or replayed a turn: %s attempts=%d calls=%d error=%v", result.Status, result.ModelAttempts, result.ToolCalls, err)
			}
			items, err := st.ListWorkItems(ctx, domain.WorkItemFilter{RunID: run.ID})
			if err != nil || len(items) != 1 || items[0].Title != "New" {
				t.Fatalf("wrong effects: %+v %v", items, err)
			}
			current, err := st.GetRunExecutionPermission(ctx, run.ID)
			if err != nil || current.Mode != target {
				t.Fatalf("live permission = %s %v", current.Mode, err)
			}
		})
	}
}

func TestAgentLoopLivePermissionSwitchOnTextOnlyReply(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "boundary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run := newStartedRunForProvider(t, st, "tool-loop", domain.Budget{MaxTurns: 4, MaxToolCalls: 8})
	service := application.NewThreadExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{})
	provider := &scriptedToolProvider{}
	provider.respond = func(request llm.ChatRequest, i int) (*llm.ChatResponse, error) {
		if i != 0 {
			return nil, fmt.Errorf("permission change replayed text response")
		}
		selection, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
			ThreadID: domain.InitialThreadID(run.ID), Mode: "auto", OperationKey: "text-only-after-model-change",
			RequestedBy: "permission_test", Reason: "change mode during the final text-only response",
		})
		if err != nil || selection.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred {
			return nil, fmt.Errorf("wanted pending change, got %s %v", selection.CurrentRunEffect, err)
		}
		return textResponse(rootActionResponse(domain.RootActionContinue, "done", "", "")), nil
	}
	result, err := newToolLoopSupervisor(st, provider).Step(ctx, run.ID)
	if err != nil || result.ModelAttempts != 1 || result.ToolCalls != 0 {
		t.Fatalf("text reply was interrupted: %+v err=%v", result, err)
	}
	current, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || current.Mode != domain.RunExecutionPermissionAuto {
		t.Fatalf("expected auto immediately after reply, got %s %v", current.Mode, err)
	}
}
