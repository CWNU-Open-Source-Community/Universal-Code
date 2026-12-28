package tui

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolrun"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

type arithmeticProvider struct {
	llm.MockProvider
	calls int
	lists bool
}

func (p *arithmeticProvider) Chat(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	p.calls++
	if p.lists && p.calls%2 == 1 {
		return &llm.ChatResponse{Provider: p.Name(), Model: req.Model, FinishReason: llm.FinishReasonToolCalls,
			ToolCalls: []llm.ToolCall{{ID: "list-" + strconv.Itoa(p.calls), Name: "workspace_list", Arguments: []byte(`{"path":".","limit":5,"version":"agent-code-tools.v1"}`)}}}, nil
	}
	return &llm.ChatResponse{Provider: p.Name(), Model: req.Model,
		Text: `{"version":"root_lifecycle.v1","action":"continue","message":"Four."}`}, nil
}
func (p *arithmeticProvider) StreamChat(ctx context.Context, req llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	response, err := p.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	out := make(chan llm.ChatChunk, 2)
	out <- llm.ChatChunk{Text: response.Text}
	out <- llm.FinalChatChunk(response)
	close(out)
	return out, nil
}

func TestTerminalIndependentAnswersDoNotDisableUnattendedGuard(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(root, "input.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w, err := workspace.NewManager(root, st).Ensure(ctx, "math")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, phase string
		guarded     bool
	}{
		{"enter", "deliver", false}, {"fallback", "deliver", false}, {"submit", "deliver", true}, {"send", "deliver", true}, {"direct", "deliver", true},
		{"enter", "plan", true}, {"enter-list", "deliver", false},
	} {
		t.Run(tc.path+"_"+tc.phase, func(t *testing.T) {
			p := &arithmeticProvider{lists: tc.path == "enter-list"}
			ref := llm.ModelRef{Provider: p.Name(), Model: llm.DefaultMockModel}
			router := llm.NewRouter(ref)
			router.RegisterProvider(p)
			checker := policy.NewDefaultChecker()
			runs := application.NewRunService(st)
			_, run, err := runs.Create(ctx, application.CreateRunRequest{
				Goal: "Answer independent arithmetic questions", WorkspaceID: w.ID, Profile: "code", Phase: tc.phase,
				ModelRoute: ref.Provider + "/" + ref.Model, Interactive: true, Budget: domain.Budget{MaxTurns: 12},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runs.Start(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
			sess, err := st.GetSession(ctx, run.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			manager := session.NewManager(st, router, checker).WithRunChatExecutor(application.NewSessionRunChatExecutor(st, router, checker))
			model, err := NewModel(ctx, sess, manager, toolrun.NewManager(st, checker))
			if err != nil {
				t.Fatal(err)
			}
			runner := application.NewAgentRunner(st, router, checker)
			if tc.path == "fallback" {
				model.WithThreadTurnSubmitter(&tuiThreadProbe{})
			}
			inputs := []string{"What is 2+2?", "What is 6-2?", "What is 8/2?"}
			if p.lists {
				inputs = []string{"List the project root.", "Recheck its directory entries.", "Did the directory contents change?"}
			}
			for _, input := range inputs {
				switch tc.path {
				case "enter", "enter-list", "fallback":
					model.input.SetValue(input)
					_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
					if cmd == nil {
						t.Fatal("Enter did not submit")
					}
					if tc.path == "fallback" {
						_, cmd = model.Update(cmd())
						if cmd == nil {
							t.Fatal("unbound Thread lookup did not submit the original Session input")
						}
					}
					done, ok := cmd().(actionDoneMsg)
					if !ok || done.err != nil || done.sourceSession != sess.ID {
						t.Fatalf("submit = %+v", done)
					}
					model.Update(done)
				case "submit":
					err = model.Submit(ctx, input)
				case "send":
					_, err = manager.Send(ctx, sess.ID, input)
				case "direct":
					_, err = runner.StepWithInput(ctx, run.ID, input)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			current, err := st.GetRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			guard, found, err := st.GetRunProgressGuard(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantCalls := 3
			if p.lists {
				wantCalls = 6
				rounds, e := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 10)
				if e != nil || len(rounds) != len(inputs) {
					t.Fatalf("stored directory checks = %+v, %v", rounds, e)
				}
				for _, round := range rounds {
					if len(round.Calls) != 1 || round.Calls[0].ToolName != "workspace_list" || round.Calls[0].Status != domain.SupervisorToolCompleted {
						t.Fatalf("expected one successful directory check per input, got %+v", round.Calls)
					}
				}
			}
			if p.calls != wantCalls {
				t.Fatalf("three explicit submissions caused %d model calls", p.calls)
			}
			if tc.guarded {
				if current.Status != domain.RunPaused || !found || guard.Reason != domain.RunProgressRepeatedAction {
					t.Fatalf("existing unattended guard changed: run=%s guard=%+v", current.Status, guard)
				}
			} else if current.Status != domain.RunRunning || found {
				t.Fatalf("independent key submissions counted as an unattended loop: run=%s guard=%+v", current.Status, guard)
			}
		})
	}
}
