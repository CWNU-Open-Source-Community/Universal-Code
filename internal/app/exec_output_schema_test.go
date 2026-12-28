package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const execOutputTestSchema = `{"$schema":"https://json-schema.org/draft/2020-12/schema","description":"schema-marker-local-only","type":"object","properties":{"summary":{"type":"string","minLength":1},"records":{"type":"array","items":{"type":"integer","minimum":1}}},"required":["summary"],"additionalProperties":false}`

func schemaFixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "response schema.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExecOutputSchemaValidatesBeforePublishing(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reply string
		mode  []string
		code  int
	}{
		{"plain", `{"summary": "synthetic", "records":[1,2]}`, nil, 0},
		{"envelope", `{"summary":"中文🚀"}`, []string{"--json"}, 0},
		{"missing required", `{"records":[1]}`, []string{"--json"}, 4},
		{"wrong type", `{"summary":7,"extra":"reply-data-fixture"}`, nil, 4},
		{"duplicate", `{"summary":"one","summary":"two"}`, nil, 4},
		{"markdown", "```\n{\"summary\":\"text\"}\n```", nil, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, provider, _ := newExecLastMessageTestApp(t)
			provider.response = execFinishResponse(tt.reply)
			target := schemaFixture(t, "unchanged")
			schema := schemaFixture(t, execOutputTestSchema)
			args := append([]string{"--workspace", "exec-ws", "--route", provider.Name() + "/model", "--output-last-message", target}, tt.mode...)
			// The option must work after a positional prompt, too.
			args = append(args, "Return a summary", "--output-schema", schema)
			err := app.execCommand(t.Context(), args)
			code := 0
			if err != nil {
				code = apperror.ExitCode(err)
			}
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d: %v", code, tt.code, err)
			}
			stdout := app.out.(*bytes.Buffer).String()
			got, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			runs, listErr := app.store.ListRuns(t.Context(), domain.RunFilter{})
			if listErr != nil || len(runs) != 1 || len(provider.requests) != 1 {
				t.Fatalf("want one run, one model call: %d %d %v", len(runs), len(provider.requests), listErr)
			}
			if strings.Contains(provider.deliveredText(), "schema-marker-local-only") {
				t.Fatal("local schema was sent to the model")
			}
			if tt.code != 0 {
				if stdout != "" || string(got) != "unchanged" || !strings.Contains(err.Error(), runs[0].ID) ||
					strings.Contains(err.Error(), "reply-data-fixture") {
					t.Fatalf("rejected reply leaked or was written; stdout=%q file=%q err=%v", stdout, got, err)
				}
				if len(tt.mode) > 0 {
					checkSchemaReceipt(t, app, runs[0].ID, true)
				}
				return
			}
			if string(got) != tt.reply {
				t.Fatalf("published file=%q, want %q", got, tt.reply)
			}
			if len(tt.mode) == 0 && stdout != tt.reply+"\n" {
				t.Fatalf("plain reply changed: %q", stdout)
			}
			if len(tt.mode) > 0 {
				var envelope map[string]any
				if err := json.Unmarshal([]byte(stdout), &envelope); err != nil || envelope["reply"] != tt.reply || envelope["stop_reason"] != "turn_finish" {
					t.Fatalf("JSON envelope changed: %v %v", envelope, err)
				}
			}
		})
	}
}

func checkSchemaReceipt(t *testing.T, app *App, runID string, finished bool) {
	t.Helper()
	var receipt map[string]any
	if err := json.Unmarshal(app.errOut.(*bytes.Buffer).Bytes(), &receipt); err != nil {
		t.Fatalf("missing recovery receipt: %v", err)
	}
	reason, _ := receipt["stop_reason"].(string)
	if receipt["run_id"] != runID || receipt["thread_id"] == nil || receipt["thread_id"] == "" ||
		reason == "" || (reason == "turn_finish") != finished || receipt["status"] == nil || receipt["turn_status"] == nil {
		t.Fatalf("incorrect recovery receipt: %v", receipt)
	}
	if _, ok := receipt["reply"]; ok || len(receipt) != 5 {
		t.Fatalf("unexpected recovery fields: %v", receipt)
	}
}

func TestExecOutputSchemaRejectsOverlappingOutputBeforeRun(t *testing.T) {
	app, provider, _ := newExecLastMessageTestApp(t)
	provider.response = execFinishResponse(`{"summary":"result"}`)
	schema := schemaFixture(t, execOutputTestSchema)
	alias := filepath.Join(filepath.Dir(schema), "alias.json")
	if err := os.Link(schema, alias); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{schema, alias} {
		err := app.execCommand(t.Context(), []string{"--workspace", "exec-ws", "--output-schema", schema,
			"--output-last-message", target, "Return a summary"})
		if apperror.ExitCode(err) != 2 || !strings.Contains(err.Error(), "--output-last-message") {
			t.Fatalf("overlap should be rejected before execution: %v", err)
		}
	}
	runs, err := app.store.ListRuns(t.Context(), domain.RunFilter{})
	if err != nil || len(runs) != 0 || len(provider.requests) != 0 {
		t.Fatalf("overlap started work: %d runs, %d calls, err=%v", len(runs), len(provider.requests), err)
	}
	if data, err := os.ReadFile(schema); err != nil || string(data) != execOutputTestSchema {
		t.Fatalf("schema changed: %q err=%v", data, err)
	}
}

func TestExecOutputSchemaWithStdinContext(t *testing.T) {
	app, provider, _ := newExecLastMessageTestApp(t)
	const reply = `{"summary":"ok"}`
	provider.response = execFinishResponse(reply)
	withExecTestStdin(t, "piped-evidence-marker")
	err := app.execCommand(t.Context(), []string{"--workspace", "exec-ws", "Summarize the input",
		"--stdin-context", "--output-schema", schemaFixture(t, execOutputTestSchema)})
	if err != nil {
		t.Fatal(err)
	}
	if got := app.out.(*bytes.Buffer).String(); got != reply+"\n" {
		t.Fatalf("validated reply = %q", got)
	}
	if text := provider.deliveredText(); !strings.Contains(text, "piped-evidence-marker") || strings.Contains(text, "schema-marker-local-only") {
		t.Fatal("provider must get the piped context but not the local schema")
	}
}

func TestExecOutputSchemaIntegerBounds(t *testing.T) {
	for _, schema := range []string{
		`{"minLength":1.0,"maxLength":1e0}`,
		`{"minItems":10e-1,"maxItems":65536.0}`,
		`{"minProperties":0.0,"maxProperties":6.5536e4}`,
	} {
		if _, err := loadExecOutputSchema(schemaFixture(t, schema), false); err != nil {
			t.Errorf("rejected integer-valued bounds %s: %v", schema, err)
		}
	}
}

func TestExecOutputSchemaRejectsInvalidInputBeforeRun(t *testing.T) {
	app, provider, _ := newExecLastMessageTestApp(t)
	for _, tt := range []struct {
		name, schema string
		flags        []string
	}{
		{"wrong keyword value", `{"type":"object","required":"name"}`, nil},
		{"other dialect", `{"$schema":"https://example.invalid/outside","type":"object"}`, nil},
		{"external reference", `{"type":"object","properties":{"item":{"$ref":"https://example.invalid/reference"}}}`, nil},
		{"local ref is outside subset", `{"$ref":"#/properties/item","properties":{"item":{"type":"string"}}}`, nil},
		{"unsupported format", `{"type":"string","format":"email"}`, nil},
		{"empty enum", `{"enum":[]}`, nil},
		{"nested empty enum", `{"properties":{"id":{"enum":[]}},"required":["id"]}`, nil},
		{"fraction rounded to integer in float64", `{"minLength":1.00000000000000001}`, nil},
		{"out of range exponent form", `{"maxProperties":6.5537e4}`, nil},
		{"negative length", `{"maxLength":-1}`, nil},
		{"oversized integer for machine bound", `{"type":"array","minItems":1e100}`, nil},
		{"invalid JSON", `not JSON`, nil},
		{"duplicate keyword", `{"type":"object","type":"array"}`, nil},
		{"document exceeds file cap", strings.Repeat(" ", execSchemaSize) + "{}", nil},
		{"incompatible stream", "{}", []string{"--stream"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--workspace", "exec-ws", "--output-schema", schemaFixture(t, tt.schema)}, tt.flags...)
			err := app.execCommand(t.Context(), append(args, "no model call"))
			if apperror.ExitCode(err) != 2 || !strings.Contains(err.Error(), "--output-schema") {
				t.Fatalf("invalid schema did not return a schema preflight error: %v", err)
			}
		})
	}
	runs, err := app.store.ListRuns(t.Context(), domain.RunFilter{})
	if err != nil || len(runs) != 0 || len(provider.requests) != 0 {
		t.Fatalf("invalid input created work: %d runs %d requests: %v", len(runs), len(provider.requests), err)
	}
}

func TestExecOutputSchemaKeepsUnfinishedTurnOutcome(t *testing.T) {
	app, provider, _ := newExecLastMessageTestApp(t)
	wire, err := json.Marshal(domain.RootAction{Version: domain.RootLifecycleVersion, Kind: domain.RootActionContinue, Message: "Partial message"})
	if err != nil {
		t.Fatal(err)
	}
	provider.response = string(wire)
	target := schemaFixture(t, "previous result")
	err = app.execCommand(t.Context(), []string{"--workspace", "exec-ws", "--max-turns", "1", "--json",
		"--output-schema", schemaFixture(t, execOutputTestSchema), "--output-last-message", target, "Unfinished task"})
	if err == nil || !strings.Contains(err.Error(), "exec turn did not finish") || apperror.ExitCode(err) != 1 {
		t.Fatalf("unfinished turn did not retain original error: %v", err)
	}
	content, readErr := os.ReadFile(target)
	if readErr != nil || string(content) != "previous result" || app.out.(*bytes.Buffer).Len() != 0 {
		t.Fatalf("unfinished turn published an output: file=%q err=%v", content, readErr)
	}
	runs, listErr := app.store.ListRuns(t.Context(), domain.RunFilter{})
	if listErr != nil || len(runs) != 1 {
		t.Fatalf("expected one unfinished run: %d err=%v", len(runs), listErr)
	}
	checkSchemaReceipt(t, app, runs[0].ID, false)
	if err := checkExecOutputSchema(nil, application.OneShotResult{}, context.Canceled); apperror.ExitCode(err) != 7 {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestExecOutputSchemaJSONBounds(t *testing.T) {
	for _, value := range []string{
		`{"\u0061":1,"a":2}`,
		`"\ude80"`,
		`"\ud83d"`,
		"null null", "1e-1025", strings.Repeat("9", 129),
		strings.Repeat("[", execSchemaMaxDepth+1) + "0" + strings.Repeat("]", execSchemaMaxDepth+1),
		"[" + strings.Repeat("0,", execSchemaMaxNodes) + "0]",
	} {
		if _, err := decodeExecSchemaJSON([]byte(value)); err == nil {
			t.Fatalf("bad JSON passed (prefix %q)", value[:min(60, len(value))])
		}
	}
	for _, value := range []string{`"\ud83d\ude80"`, `"literal \\ud800"`, "1.2e-1024", "9007199254740993", `[{"a":1},{"a":2}]`} {
		if _, err := decodeExecSchemaJSON([]byte(value)); err != nil {
			t.Fatalf("safe JSON failed %q: %v", value, err)
		}
	}
}
