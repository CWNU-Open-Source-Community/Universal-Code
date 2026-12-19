package application

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

type simulatedSegmentStore struct {
	AgentRunnerStore
	supervisorToolBoundaryStore
	advances int
}

func (s *simulatedSegmentStore) AdvanceSupervisorToolSegment(_ context.Context, cp domain.SupervisorCheckpoint) (domain.SupervisorCheckpoint, session.Message, bool, error) {
	s.advances++
	cp.NextTurn++
	cp.AttemptID = fmt.Sprintf("next-%d", cp.NextTurn)
	user := session.NewMessage("session", "user", cp.PendingInput)
	user.ID = 12
	return cp, user, true, nil
}

func segmentHistoryCall(t *testing.T, turn domain.SupervisorTurn, name string, page any) domain.SupervisorToolCall {
	t.Helper()
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
		Version: supervisorToolResultVersion, Tool: name, Status: "completed", Stdout: string(data),
		Metadata: map[string]string{"history_recall": "true", "untrusted_output": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := turn.Checkpoint
	return domain.SupervisorToolCall{RunID: turn.Run.ID, AttemptID: cp.AttemptID, Turn: cp.NextTurn,
		ToolName: name, Status: domain.SupervisorToolCompleted, ResultJSON: string(receipt),
		CallID: "recall", PayloadJSON: "{}"}
}

func TestSupervisorSegmentContinuationKeepsOnlyAnOpaqueRecallMiss(t *testing.T) {
	turn := domain.SupervisorTurn{Run: domain.Run{ID: "run", SessionID: "session"},
		Checkpoint: domain.SupervisorCheckpoint{RunID: "run", NextTurn: 1, AttemptID: "attempt"}}
	for _, name := range []string{"history_read", "history_search"} {
		call := domain.SupervisorToolCall{RunID: turn.Run.ID, AttemptID: turn.Checkpoint.AttemptID, Turn: 1,
			CallID: "miss", ToolName: name, Status: domain.SupervisorToolFailed, ErrorCode: string(apperror.CodeNotFound)}
		fields := map[string]string{"version": supervisorToolResultVersion, "tool": name,
			"status": string(call.Status), "code": call.ErrorCode, "message": "diagnostic must remain in the durable record"}
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		call.ResultJSON = string(raw)
		projected, err := supervisorToolContextResult(call)
		var visible map[string]string
		if err != nil || json.Unmarshal([]byte(projected), &visible) != nil || len(visible) != 5 || visible["message"] == "" || strings.Contains(projected, "diagnostic") ||
			visible["version"] != supervisorToolResultVersion || visible["tool"] != name || visible["status"] != "failed" ||
			visible["code"] != call.ErrorCode || !supervisorSegmentRecall(turn, call) {
			t.Fatal("failed recall did not preserve a generic failure and code")
		}
		for _, tc := range []string{"stdout", "stderr", "metadata", "truncated", "unknown", "duplicate", "status", "code", "foreign", "checkpoint", "attempt", "denied", "failure"} {
			t.Run(name+"/"+tc, func(t *testing.T) {
				bad := call
				current := turn
				switch tc {
				case "duplicate":
					bad.ResultJSON = `{"message":"another",` + call.ResultJSON[1:]
				case "status":
					bad.ResultJSON = strings.Replace(call.ResultJSON, `"failed"`, `"completed"`, 1)
				case "code":
					bad.ErrorCode = string(apperror.CodeConflict)
				case "foreign":
					bad.RunID = "other"
				case "checkpoint":
					current.Checkpoint.RunID = "other"
				case "attempt":
					bad.AttemptID = "other"
				case "denied":
					bad.Status = domain.SupervisorToolDenied
				case "failure":
					bad.ErrorCode = string(apperror.CodeInvalidArgument)
					bad.ResultJSON = strings.Replace(call.ResultJSON, call.ErrorCode, bad.ErrorCode, 1)
				default:
					bad.ResultJSON = `{"` + tc + `":"data",` + call.ResultJSON[1:]
				}
				if supervisorSegmentRecall(current, bad) {
					t.Fatal("accepted an unverified or data-bearing recall failure")
				}
			})
		}
	}
}

func TestSupervisorSegmentContinuationChecksRecallSources(t *testing.T) {
	turn := domain.SupervisorTurn{Run: domain.Run{ID: "run", SessionID: "session"},
		Checkpoint: domain.SupervisorCheckpoint{RunID: "run", NextTurn: 1, AttemptID: "attempt"}}
	record := domain.HistoryRecord{RunID: "run", SessionID: "session", Kind: "tool_call", SourceKind: session.SourceToolResult, Status: "completed"}
	search := domain.HistorySearchResult{RunID: "run", Version: domain.HistoryRecallVersion, Records: []domain.HistoryRecord{}}
	read := domain.HistoryReadResult{RunID: "run", Version: domain.HistoryRecallVersion, Record: record}
	if !supervisorSegmentRecall(turn, segmentHistoryCall(t, turn, "history_search", search)) ||
		!supervisorSegmentRecall(turn, segmentHistoryCall(t, turn, "history_read", read)) {
		t.Fatal("lost an empty search or exact local tool result")
	}
	if codingReplayTool("history_read") || codingReplayTool("history_search") {
		t.Fatal("recall must stay out of persistent coding history")
	}
	for _, test := range []string{"run", "session", "expires", "note", "memory", "source", "pending", "instructions", "attempt"} {
		t.Run(test, func(t *testing.T) {
			bad := record
			page := search
			switch test {
			case "run":
				bad.RunID = "foreign"
			case "session":
				bad.SessionID = "foreign"
			case "expires":
				bad.RetentionUntil = "limited"
			case "note", "memory":
				bad.Kind = test
			case "source":
				bad.SourceKind = session.SourceOperatorMessage
			case "pending":
				bad.Status = "pending"
			case "instructions":
				page.InstructionAuthorized = true
			}
			page.Records = []domain.HistoryRecord{record, bad}
			call := segmentHistoryCall(t, turn, "history_search", page)
			if test == "attempt" {
				call.AttemptID = "other"
			}
			if supervisorSegmentRecall(turn, call) {
				t.Fatal("accepted an ineligible recall page")
			}
		})
	}
}

func TestSupervisorSegmentContinuationKeepsVerifiedScreenshotsAcrossTwoBoundaries(t *testing.T) {
	service, st, cp, first := newScreenshotEvidenceFixture(t, false)
	cp.PendingInput = "Inspect the page"
	turn := domain.SupervisorTurn{OperatorSteering: true, Checkpoint: cp, Run: domain.Run{ID: cp.RunID, SessionID: "session", Budget: domain.Budget{MaxTurns: 4}}}
	ref := llm.ModelRef{Provider: "screenshot-vision", Model: "vision-test"}
	router := llm.NewRouter(ref)
	router.RegisterProvider(screenshotVisionProvider{state: llm.VisionSupported})
	runner := &AgentRunner{store: &simulatedSegmentStore{}, router: router, browserActions: service}
	p := &agentTurnPreparation{ref: ref, codingReplayBinding: "binding", context: agentTurnContext{threadEndTurn: true}, toolRounds: st.rounds}
	p.tools.permission.ID = "permission"
	p.tools.options.BrowserActions.Capabilities.Available = true
	p.tools.options.BrowserActions.Authority = json.RawMessage(first.AuthorityJSON)
	advance := func(prior supervisorSegmentContinuation) supervisorSegmentContinuation {
		t.Helper()
		base := prior.messages
		if !prior.active() {
			base = []llm.Message{{Role: "user", Content: cp.PendingInput}}
		}
		req, err := supervisorRequestWithToolRounds(llm.ChatRequest{Messages: base, Tools: []llm.ToolSpec{{Name: first.ToolName}}}, p.toolRounds)
		if err != nil {
			t.Fatal(err)
		}
		next, err := runner.continueSupervisorSegment(t.Context(), turn, p, req, p.layout, prior, nil, supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true}, supervisorSegmentWork{})
		if err != nil {
			t.Fatal(err)
		}
		if len(next.messages) != len(base)+2 {
			t.Fatal("lost the new pair")
		}
		result := next.messages[len(base)+1]
		if len(result.Images) != 1 || llm.ValidateMessageImages(result) != nil || strings.Count(result.Content, `"pixels_supplied":true`) != 1 {
			t.Fatal("expected one validated screenshot and one coverage note")
		}
		return next
	}
	prior := advance(supervisorSegmentContinuation{})
	if prior.screenshotsCurrent(p, router) {
		t.Fatal("accepted a screenshot call ID alias")
	}
	p.toolRounds = nil
	p.tools.options.BrowserActions.Authority = json.RawMessage("{}")
	if prior.screenshotsCurrent(p, router) {
		t.Fatal("accepted a different browser authority")
	}
	p.tools.options.BrowserActions.Authority = json.RawMessage(first.AuthorityJSON)
	router.RegisterProvider(screenshotVisionProvider{state: llm.VisionUnsupported})
	if prior.screenshotsCurrent(p, router) {
		t.Fatal("accepted changed model vision support")
	}
	router.RegisterProvider(screenshotVisionProvider{state: llm.VisionSupported})

	turn.Checkpoint, turn.Recovered = prior.checkpoint, true
	fresh := *p
	fresh.layout.HistoryCount = 2
	fresh.context.history = []session.Message{prior.user, session.NewEvidenceMessage("session", session.SourceToolResult, "supervisor-tools:"+cp.AttemptID, "recorded")}
	fresh.input.boundaryReceipt.Returned = 1
	fresh.input.boundaryContext = "recorded"
	fresh.input.modelInput = supervisorBoundaryInputDelivery(cp.PendingInput, 1)
	fresh.request.Messages = []llm.Message{{Role: "user", Content: cp.PendingInput}, {Role: "user", Content: "recorded"}, {Role: "user", Content: fresh.input.modelInput}, toolBoundaryEvidenceMessage("session", prior.checkpoint.AttemptID, "recorded")}
	bad := prior
	bad.messages = slices.Clone(prior.messages)
	bad.messages[2].Images = slices.Clone(prior.messages[2].Images)
	bad.messages[2].Images[0].SHA256 = "tampered"
	if bad.take(turn, &fresh).active() {
		t.Fatal("carried a corrupted screenshot")
	}
	prior = prior.take(turn, &fresh)
	if !prior.active() || !prior.screenshotsCurrent(p, router) {
		t.Fatal("lost a verified screenshot under unchanged authority")
	}

	// A second attempt has a different operation key. Its store cannot
	// serve the old attempt's ledger or artifact.
	second := first
	second.AttemptID, second.AgentAttemptID, second.Turn, second.CallID = turn.Checkpoint.AttemptID, turn.Checkpoint.AttemptID, turn.Checkpoint.NextTurn, "call-screen-two"
	oldPath := fullCDPScreenshotRelativePath(first.RunID, supervisorBrowserScreenshotOperationKey(first))
	newPath := fullCDPScreenshotRelativePath(second.RunID, supervisorBrowserScreenshotOperationKey(second))
	second.ResultJSON = strings.ReplaceAll(first.ResultJSON, filepath.Base(oldPath), filepath.Base(newPath))
	pixels := prior.messages[2].Images[0].Data
	if err := os.WriteFile(filepath.Join(st.workspace.RootPath, newPath), pixels, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(st.workspace.RootPath, oldPath)); err != nil {
		t.Fatal(err)
	}
	round := st.rounds[0]
	round.Turn, round.AttemptID, round.Calls = second.Turn, second.AttemptID, []domain.SupervisorToolCall{second}
	st.rounds = []domain.SupervisorToolRound{round}
	p.toolRounds = st.rounds
	next := advance(prior)
	total, err := supervisorImageBytes(llm.ChatRequest{Messages: next.messages})
	if err != nil || total != 2*len(pixels) || !reflect.DeepEqual(next.messages[:3], prior.messages) {
		t.Fatal("older screenshot changed or was counted incorrectly")
	}
}

func TestSupervisorSegmentContinuationKeepsTextOnlyBrowserEvidence(t *testing.T) {
	_, _, cp, screenshot := newScreenshotEvidenceFixture(t, false)
	cp.PendingInput = "Build and inspect the page"
	ref := llm.ModelRef{Provider: "screenshot-vision", Model: "vision-test"}
	store := &simulatedSegmentStore{}
	router := llm.NewRouter(ref)
	router.RegisterProvider(screenshotVisionProvider{state: llm.VisionUnsupported})
	runner := &AgentRunner{store: store, router: router}
	turn := domain.SupervisorTurn{OperatorSteering: true, Checkpoint: cp, Run: domain.Run{ID: cp.RunID, SessionID: "session", Budget: domain.Budget{MaxTurns: 4}}}
	p := &agentTurnPreparation{ref: ref, codingReplayBinding: "binding", context: agentTurnContext{threadEndTurn: true}}
	p.tools.permission.ID = "permission"
	p.tools.options.HistoryRecall = true
	names := []string{"browser_status", "workspace_change", "browser_navigate", "browser_snapshot", "browser_screenshot", "run_code"}
	for i := 0; i < domain.MaxSupervisorToolRounds; i++ {
		name := names[i%len(names)]
		call := boundaryBudgetCall(t, fmt.Sprint("mixed-", i), name, map[string]any{"status": "ok"})
		if name == "browser_screenshot" {
			call = screenshot
			call.CallID = fmt.Sprint("screen-", i)
		}
		call.RunID, call.AttemptID, call.Turn = cp.RunID, cp.AttemptID, cp.NextTurn
		call.Round, call.ModelAttempt, call.Position = i+1, i+1, 1
		if call.PayloadJSON == "" {
			call.PayloadJSON, call.AuthorityJSON = "{}", "{}"
		}
		call.CreatedAt, call.CompletedAt = screenshot.CreatedAt, screenshot.CompletedAt
		p.toolRounds = append(p.toolRounds, domain.SupervisorToolRound{RunID: cp.RunID, AttemptID: cp.AttemptID, Turn: cp.NextTurn, Round: i + 1, ModelAttempt: i + 1, Calls: []domain.SupervisorToolCall{call}, CreatedAt: call.CreatedAt, CompletedAt: call.CompletedAt})
	}
	recall := segmentHistoryCall(t, turn, "history_search", domain.HistorySearchResult{
		RunID: turn.Run.ID, Version: domain.HistoryRecallVersion,
		Records: []domain.HistoryRecord{{RunID: turn.Run.ID, SessionID: turn.Run.SessionID, Kind: "tool_call", SourceKind: session.SourceToolResult, Status: "completed"}},
	})
	recall.Round, recall.ModelAttempt, recall.Position = 2, 2, 2
	recall.CreatedAt, recall.CompletedAt = screenshot.CreatedAt, screenshot.CompletedAt
	p.toolRounds[1].Calls = append(p.toolRounds[1].Calls, recall)
	miss := recall
	miss.Round, miss.ModelAttempt, miss.CallID, miss.ToolName = 3, 3, "missing", "history_read"
	miss.Status, miss.ErrorCode = domain.SupervisorToolFailed, string(apperror.CodeNotFound)
	data, err := json.Marshal(map[string]string{"version": supervisorToolResultVersion, "tool": miss.ToolName,
		"status": string(miss.Status), "code": miss.ErrorCode, "message": "raw diagnostic"})
	if err != nil {
		t.Fatal(err)
	}
	miss.ResultJSON = string(data)
	p.toolRounds[2].Calls = append(p.toolRounds[2].Calls, miss)
	req, err := supervisorRequestWithToolRounds(llm.ChatRequest{Messages: []llm.Message{{Role: "user", Content: cp.PendingInput}},
		Tools: []llm.ToolSpec{{Name: "workspace_read"}, {Name: "history_search"}, {Name: "history_read"}}}, p.toolRounds)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := runner.supervisorBrowserImages(t.Context(), cp, ref, req, p.toolRounds)
	if err != nil {
		t.Fatal(err)
	}
	full := supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true}
	advance := func() supervisorSegmentContinuation {
		next, err := runner.continueSupervisorSegment(t.Context(), turn, p, req, p.layout, supervisorSegmentContinuation{}, nil, full, supervisorSegmentWork{})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	next := advance()
	if !next.active() || !reflect.DeepEqual(expected.Messages, next.messages) ||
		!strings.Contains(next.messages[10].Content, `"pixels_supplied":false`) || !strings.Contains(next.messages[10].Content, "Do not claim visual inspection") {
		t.Fatal("mixed native pairs or screenshot limitation changed during rollover")
	}
	missing := next.messages[6].ToolResults[1]
	if !missing.IsError || !strings.Contains(missing.Content, miss.ErrorCode) || strings.Contains(missing.Content, "raw diagnostic") {
		t.Fatal("failed lookup crossed a boundary with a raw diagnostic or incorrect status")
	}
	if codingReplayTool("browser_snapshot") {
		t.Fatal("browser data unexpectedly became eligible for durable coding replay")
	}

	for _, tc := range []string{"lease", "permission", "session", "recall", "history", "binding", "steering", "commands", "changed commands", "valid"} {
		t.Run(tc, func(t *testing.T) {
			c := next
			active := turn
			active.Checkpoint = c.checkpoint
			fresh := *p
			fresh.toolRounds = nil
			fresh.layout.HistoryCount = 2
			fresh.context.history = []session.Message{next.user, session.NewEvidenceMessage("session", session.SourceToolResult, "supervisor-tools:"+cp.AttemptID, "recorded")}
			fresh.input.boundaryReceipt.Returned = len(p.toolRounds)
			fresh.input.boundaryContext = "recorded"
			fresh.input.modelInput = supervisorBoundaryInputDelivery(cp.PendingInput, len(p.toolRounds))
			fresh.request.Messages = []llm.Message{{Role: "user", Content: cp.PendingInput}, {Role: "user", Content: "recorded"}, {Role: "user", Content: fresh.input.modelInput}, toolBoundaryEvidenceMessage("session", c.checkpoint.AttemptID, "recorded")}
			switch tc {
			case "lease":
				active.Checkpoint.LeaseGeneration++
			case "permission":
				fresh.tools.permission.ID = "changed"
			case "session":
				active.Run.SessionID = "other"
			case "recall":
				fresh.tools.options.HistoryRecall = false
			case "history":
				fresh.context.history[1].Provenance.SourceRef = "other"
			case "commands", "changed commands":
				note := llm.Message{Role: "system", Content: supervisorProjectCommandsPrefix + "test.go"}
				c.messages = slices.Insert(slices.Clone(c.messages), 1, note)
				if tc == "changed commands" {
					note.Content += " changed"
				}
				fresh.request.Messages = slices.Insert(fresh.request.Messages, 3, note)
			case "binding":
				fresh.codingReplayBinding = "other"
			case "steering":
				fresh.input.pendingInstructions++
			}
			if got := c.take(active, &fresh); got.active() != (tc == "valid" || tc == "commands") || c.active() {
				t.Fatal("continuation did not check current source and consume it once")
			}
		})
	}
	delivered := slices.Clone(next.messages)
	delivered[len(delivered)-1].Content = supervisorRuntimeFactsPrefix + "Run tool calls left: 37"
	next.keepLastAdvisory(delivered)
	if !reflect.DeepEqual(next.messages, delivered) {
		t.Fatal("the delivery advisory was lost after a mixed browser boundary")
	}
	p.tools.options.HistoryRecall = false
	if advance().active() {
		t.Fatal("advanced a segment after recall became unavailable")
	}
	p.tools.options.HistoryRecall = true
	turn.Recovered = true
	if advance().active() {
		t.Fatal("advanced a recovered attempt with no live transcript")
	}
	turn.Recovered = false
	req.Messages[1].Replay = &llm.ProviderReplay{}
	if advance().active() {
		t.Fatal("carried private replay")
	}
	req.Messages[1].Replay = nil
	req.Messages[2].Images = []llm.ImagePart{{}}
	if advance().active() {
		t.Fatal("carried image data")
	}
	req.Messages[2].Images = nil
	full.ToolBudgetZero = true
	if advance().active() {
		t.Fatal("passed a hard tool limit")
	}
	full.ToolBudgetZero = false
	full.ContextPressure = true
	if advance().active() {
		t.Fatal("advanced under context pressure")
	}
	full.ContextPressure = false
	turn.Run.Budget.MaxTurns = cp.NextTurn
	if advance().active() {
		t.Fatal("passed a hard turn limit")
	}
	turn.Run.Budget.MaxTurns++
	router.RegisterProvider(screenshotVisionProvider{state: llm.VisionSupported})
	if advance().active() || store.advances != 1 {
		t.Fatal("a blocked request advanced the store")
	}
}
