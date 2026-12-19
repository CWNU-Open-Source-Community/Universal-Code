package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSupervisorVisibleReadsReuseWholeAndContainedPages(t *testing.T) {
	rounds := coveragePhase3Rounds(t, 4)
	original := stringMustMarshal(rounds)
	var previous, baseline llm.ChatRequest
	for n, round := range rounds {
		current, err := supervisorRequestWithToolRounds(llm.ChatRequest{}, rounds[:n+1])
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 && !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
			t.Fatal("appending a round changed an earlier message")
		}
		// An isolated round cannot refer to other batches. Combine the
		// original views to measure the same native calls without reuse.
		one, err := supervisorRequestWithToolRounds(llm.ChatRequest{}, []domain.SupervisorToolRound{round})
		if err != nil {
			t.Fatal(err)
		}
		baseline.Messages = append(baseline.Messages, one.Messages...)
		previous = current
	}
	// The last four calls are two repeated pages, another full SVG and
	// the first 120 lines of a previously delivered 200-line CSS page.
	sources := map[int][][2]int{2: {{0, 1}, {0, 2}}, 3: {{1, 2}, {0, 0}}}
	for i, round := range rounds {
		a, b := previous.Messages[i*2], previous.Messages[i*2+1]
		for j, call := range round.Calls {
			got, want := b.ToolResults[j], baseline.Messages[i*2+1].ToolResults[j]
			if a.ToolCalls[j].ID != call.CallID || string(a.ToolCalls[j].Arguments) != call.PayloadJSON ||
				got.ToolCallID != call.CallID || got.IsError {
				t.Fatal("changed a native call/result pair")
			}
			if i < 2 {
				if !reflect.DeepEqual(got, want) {
					t.Fatal("changed a first observation")
				}
				continue
			}
			src := sources[i][j]
			var source, before, after supervisorToolResultEnvelope
			var page, projected map[string]any
			if json.Unmarshal([]byte(previous.Messages[2*src[0]+1].ToolResults[src[1]].Content), &source) != nil ||
				json.Unmarshal([]byte(want.Content), &before) != nil || json.Unmarshal([]byte(got.Content), &after) != nil ||
				json.Unmarshal([]byte(before.Stdout), &page) != nil || json.Unmarshal([]byte(after.Stdout), &projected) != nil {
				t.Fatal("invalid result")
			}
			if projected["content"] != nil || !reflect.DeepEqual(projected["content_from"], map[string]any{"artifact_stdout_id": source.Metadata["artifact_stdout_id"]}) {
				t.Fatalf("wrong source for round %d call %d", i+1, j+1)
			}
			delete(page, "content")
			delete(projected, "content_from")
			before.Stdout, after.Stdout = "", ""
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(page, projected) {
				t.Fatal("a range, hash, artifact or other observation was lost")
			}
		}
	}
	if original != stringMustMarshal(rounds) {
		t.Fatal("changed the sealed tool ledger")
	}
	before, after := estimateModelRequestTokens(baseline), estimateModelRequestTokens(previous)
	t.Logf("pelican four-round native history: %d -> %d estimated input tokens", before, after)
	if after*4 >= before*3 {
		t.Fatal("duplicate pages did not save a quarter of the fixture's estimated tokens")
	}
	plan, err := supervisorSegmentReceiptPlan(rounds, 2, supervisorSegmentReceiptTokenBudget, rounds[0].AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := supervisorRequestWithSegmentReceipt(llm.ChatRequest{}, plan, "session", rounds[0].AttemptID)
	if err != nil || !reflect.DeepEqual(rebuilt.Messages[1:], baseline.Messages[4:]) {
		t.Fatalf("receipt eviction left a dangling reference: %v", err)
	}
}

func TestSupervisorVisibleReadsRequireMatchingEvidence(t *testing.T) {
	source := recordedWorkspacePages(t)[0]
	for _, tc := range []struct {
		name   string
		change func(*domain.SupervisorToolCall)
	}{
		{"unrelated authority", func(c *domain.SupervisorToolCall) { c.AuthorityJSON = `{}` }},
		{"failed", func(c *domain.SupervisorToolCall) { c.Status, c.ErrorCode = domain.SupervisorToolFailed, "failure" }},
		{"denied", func(c *domain.SupervisorToolCall) { c.Status, c.ErrorCode = domain.SupervisorToolDenied, "denied" }},
		{"error code", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(_ map[string]any, e *supervisorToolResultEnvelope) { e.Code = "failure" })
		}},
		{"redacted", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(p map[string]any, _ *supervisorToolResultEnvelope) { p["redaction_count"] = 1 })
		}},
		{"changed body", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(p map[string]any, _ *supervisorToolResultEnvelope) {
				p["content"] = "changed" + p["content"].(string)
			})
		}},
		{"changed hash", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(p map[string]any, e *supervisorToolResultEnvelope) {
				p["content_sha256"] = strings.Repeat("d", 64)
				e.Metadata["content_sha256"] = p["content_sha256"].(string)
			})
		}},
		{"changed generation", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(_ map[string]any, e *supervisorToolResultEnvelope) {
				e.Metadata["capability_generation"] = strings.Repeat("a", 64)
			})
		}},
		{"clipped envelope", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(_ map[string]any, e *supervisorToolResultEnvelope) { e.Truncated = true })
		}},
		{"incomplete range", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(p map[string]any, _ *supervisorToolResultEnvelope) { p["content"] = "one line" })
		}},
		{"oversized receipt", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(_ map[string]any, e *supervisorToolResultEnvelope) {
				e.Stderr = strings.Repeat("x", llm.MaxProviderToolResultSize)
			})
		}},
		{"no artifact", func(c *domain.SupervisorToolCall) {
			*c = coverageMutatePage(t, *c, func(_ map[string]any, e *supervisorToolResultEnvelope) { delete(e.Metadata, "artifact_stdout_id") })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := source
			changed.CallID = "changed"
			tc.change(&changed)
			for _, pair := range [][2]domain.SupervisorToolCall{{changed, source}, {source, changed}} {
				request, err := supervisorRequestWithToolRounds(llm.ChatRequest{}, []domain.SupervisorToolRound{coverageTestRound(t, 1, pair[0], pair[1])})
				if err != nil {
					t.Fatal(err)
				}
				for i, call := range pair {
					want, err := supervisorToolContextResult(call)
					if err != nil || request.Messages[1].ToolResults[i].Content != want {
						t.Fatalf("unexpected reuse: %v", err)
					}
				}
			}
		})
	}
}

func TestSupervisorVisibleReadsSurviveScheduling(t *testing.T) {
	read, write := replacedReadPair(t)
	withArtifact := func(c domain.SupervisorToolCall, id string) domain.SupervisorToolCall {
		c.CallID = id
		return coverageMutatePage(t, c, func(_ map[string]any, e *supervisorToolResultEnvelope) {
			e.Metadata["artifact_stdout_id"] = "artifact-" + id
		})
	}
	first, again := withArtifact(read, "first"), withArtifact(read, "again")
	rounds := []domain.SupervisorToolRound{coverageTestRound(t, 1, first, again), coverageTestRound(t, 2, write)}
	base := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "history_read"}}}
	request, err := supervisorRequestWithToolRounds(base, rounds)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(request.Messages[1].ToolResults[1].Content, "content_from") {
		t.Fatal("same-batch repeat was not projected")
	}
	got := supervisorSchedulingContext(request, supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true}, rounds, "session")
	if !reflect.DeepEqual(got.Messages, request.Messages) || !strings.Contains(got.Messages[1].ToolResults[0].Content, "old-body") {
		t.Fatal("scheduling removed an active reference target")
	}
}

func TestSupervisorVisibleReadsKeepOverlapsAndDirectSources(t *testing.T) {
	makeRead := func(id string, start, end int) domain.SupervisorToolCall {
		call := coverageTestCall(t, id, "index.html", start, end, 12, 100)
		return coverageMutatePage(t, call, func(page map[string]any, env *supervisorToolResultEnvelope) {
			env.Metadata = map[string]string{"artifact_stdout_id": id + "-artifact"}
			page["future_field"] = json.Number("9007199254740993")
		})
	}
	round := coverageTestRound(t, 1, makeRead("first", 2, 8), makeRead("part", 3, 6),
		makeRead("nested", 4, 5), makeRead("overlap", 5, 10))
	request, err := supervisorRequestWithToolRounds(llm.ChatRequest{}, []domain.SupervisorToolRound{round})
	if err != nil {
		t.Fatal(err)
	}
	for i, result := range request.Messages[1].ToolResults {
		if i == 0 || i == 3 {
			want, err := supervisorToolContextResult(round.Calls[i])
			if err != nil || result.Content != want {
				t.Fatal("a range with new lines lost its original text")
			}
			continue
		}
		if !strings.Contains(result.Content, "first-artifact") || !strings.Contains(result.Content, "9007199254740993") ||
			strings.Contains(result.Content, "line-") {
			t.Fatal("nested page used a chained source or lost numeric precision")
		}
	}
}

func TestSupervisorMissingRecallProjection(t *testing.T) {
	for _, tool := range []string{"history_read", "history_search"} {
		t.Run(tool, func(t *testing.T) {
			// The Store re-encodes failures as sorted maps.
			fields := map[string]string{
				"version": supervisorToolResultVersion, "tool": tool, "status": "failed",
				"code": "NOT_FOUND", "message": "missing <private-source> diagnostic",
			}
			original := stringMustMarshal(fields)
			call := domain.SupervisorToolCall{
				ToolName: tool, Status: domain.SupervisorToolFailed, ErrorCode: "NOT_FOUND", ResultJSON: original,
			}
			got, err := supervisorToolContextResult(call)
			var projected map[string]string
			if !supervisorMissingRecall(call) || err != nil || json.Unmarshal([]byte(got), &projected) != nil {
				t.Fatalf("canonical recall failure rejected: %v", err)
			}
			fields["message"] = "This history source is unavailable in the current Thread. Search for available sources with history_search first."
			if !reflect.DeepEqual(projected, fields) || call.ResultJSON != original {
				t.Fatal("changed stored evidence, lost failure status or leaked the original diagnostic")
			}
			for _, change := range []func(*domain.SupervisorToolCall){
				func(c *domain.SupervisorToolCall) { c.ToolName = "workspace_read" },
				func(c *domain.SupervisorToolCall) { c.Status = domain.SupervisorToolDenied },
				func(c *domain.SupervisorToolCall) { c.ErrorCode = "POLICY_DENIED" },
			} {
				other := call
				change(&other)
				if supervisorMissingRecall(other) {
					t.Fatal("accepted a conflicting ledger entry")
				}
			}
			for name, invalid := range map[string]string{
				"wrong version":        strings.Replace(original, supervisorToolResultVersion, "other", 1),
				"wrong tool":           strings.Replace(original, tool, "other", 1),
				"wrong status":         strings.Replace(original, "failed", "completed", 1),
				"wrong code":           strings.Replace(original, "NOT_FOUND", "INVALID_ARGUMENT", 1),
				"missing message":      strings.Replace(original, `"message":"missing \u003cprivate-source\u003e diagnostic",`, "", 1),
				"empty message":        strings.Replace(original, `missing \u003cprivate-source\u003e diagnostic`, "", 1),
				"unknown":              `{"additional":"extra",` + original[1:],
				"stdout":               `{"stdout":"data",` + original[1:],
				"empty stdout":         `{"stdout":"",` + original[1:],
				"duplicate":            `{"code":"NOT_FOUND",` + original[1:],
				"alternate encoding":   strings.Replace(original, `\u003c`, "<", 1),
				"noncanonical spacing": original + " ",
				"multiple values":      original + "{}",
			} {
				bad := call
				bad.ResultJSON = invalid
				if original == invalid || supervisorMissingRecall(bad) {
					t.Fatalf("accepted %s", name)
				}
			}
		})
	}
}
