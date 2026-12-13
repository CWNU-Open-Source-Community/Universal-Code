package toolgateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

func TestCommandRuntimeDefaultShellPublishedSchemaAndNormalization(t *testing.T) {
	adapter := commandruntimeadapter.HostUnsandboxed(strings.Repeat("a", 64))
	definition := CommandRuntimeDefinitionForAdapter(adapter)
	t.Logf("published host command schema: %d bytes", len(definition.InputSchema))
	var structure struct {
		OneOf []map[string]json.RawMessage `json:"oneOf"`
	}
	if err := json.Unmarshal(definition.InputSchema, &structure); err != nil {
		t.Fatal(err)
	}
	for _, branch := range structure.OneOf {
		if _, duplicated := branch["properties"]; duplicated {
			t.Fatal("input branch duplicated the shared field definitions")
		}
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("default-shell.json", bytes.NewReader(definition.InputSchema)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("default-shell.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, payload string
		valid         bool
	}{
		{"default", `{"command":"echo ok"}`, true},
		{"foreground", `{"command":"echo ok","cwd":"src","timeout":25000,"run_in_background":false}`, true},
		{"background", `{"command":"node server.cjs","run_in_background":true}`, true},
		{"background_timeout", `{"command":"node server.cjs","timeout":40000,"run_in_background":true}`, true},
		{"empty", `{"command":""}`, false},
		{"null_command", `{"command":null}`, false},
		{"null_cwd", `{"command":"echo ok","cwd":null}`, false},
		{"null_timeout", `{"command":"echo ok","timeout":null}`, false},
		{"null_background", `{"command":"echo ok","run_in_background":null}`, false},
		{"empty_cwd", `{"command":"echo ok","cwd":""}`, false},
		{"mixed", `{"command":"echo ok","version":"command-runtime.v2","action":"run"}`, false},
		{"legacy_with_simple_field", `{"version":"command-runtime.v2","action":"list","timeout":1000}`, false},
		{"shell_override", `{"command":"echo ok","shell":"cmd.exe"}`, false},
		{"foreground_long", `{"command":"echo ok","timeout":25001}`, false},
		{"foreground_false_long", `{"command":"echo ok","timeout":25001,"run_in_background":false}`, false},
		{"negative_timeout", `{"command":"echo ok","timeout":-1}`, false},
		{"fractional_timeout", `{"command":"echo ok","timeout":1.5}`, false},
		{"background_long", `{"command":"echo ok","timeout":1800001,"run_in_background":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var value any
			if err := json.Unmarshal([]byte(tc.payload), &value); err != nil {
				t.Fatal(err)
			}
			schemaErr := schema.Validate(value)
			canonical, err := NormalizeCommandRuntimePayloadForAdapter([]byte(tc.payload), adapter)
			if (schemaErr == nil) != tc.valid || (err == nil) != tc.valid {
				t.Fatalf("schema/runtime mismatch valid=%t schema=%v normalizer=%v", tc.valid, schemaErr, err)
			}
			if !tc.valid {
				return
			}
			input, durable, err := normalizeCommandRuntimePayload(canonical)
			if err != nil || !bytes.Equal(canonical, durable) || len(input.Commands) != 1 {
				t.Fatalf("not a canonical durable v2 call: %s err=%v", canonical, err)
			}
			_ = json.Unmarshal(canonical, &value)
			if err := schema.Validate(value); err != nil {
				t.Fatalf("published shared schema rejected the equivalent legacy input: %s %v", canonical, err)
			}
			command := input.Commands[0]
			if command.Profile != runner.DefaultCommandRuntimeShellProfile() || command.Network != runner.CommandRuntimeNetworkHost ||
				command.Executable != "" || command.Arguments != nil || command.Environment == nil ||
				command.StdinPolicy != runner.CommandRuntimeStdinClosed || !command.CloseInitialStdin || command.Credentials != runner.CommandRuntimeCredentialsNone {
				t.Fatalf("unsafe or incorrect host defaults: %+v", command)
			}
			background := strings.HasPrefix(tc.name, "background")
			if background != (input.Action == CommandRuntimeActionStart) || background != (command.WorkspaceMode == runner.CommandRuntimeWorkspaceSharedService) {
				t.Fatalf("incorrect job/workspace mode: %+v", input)
			}
			if tc.name == "default" && (command.WorkingDirectory != "." || command.TimeoutMilliseconds != 10000) {
				t.Fatal("foreground defaults changed")
			}
			if tc.name == "background" && command.TimeoutMilliseconds != 1800000 {
				t.Fatal("background default changed")
			}
		})
	}
	for _, raw := range []json.RawMessage{
		commandRuntimeObservationPayload("read", new(int)),
		commandRuntimeObservationPayload("wait", intPointer(3000)),
		commandRuntimeObservationPayload("cancel", intPointer(1000)),
	} {
		var value any
		_ = json.Unmarshal(raw, &value)
		if err := schema.Validate(value); err != nil {
			t.Fatalf("published mixed schema rejects existing Job API: %s %v", raw, err)
		}
		if _, err := NormalizeCommandRuntimePayloadForAdapter(raw, adapter); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommandRuntimeZeroArgumentProcessRoundTrip(t *testing.T) {
	adapter := commandruntimeadapter.HostUnsandboxed(strings.Repeat("a", 64))
	payload := json.RawMessage(`{"version":"command-runtime.v2","action":"start","commands":[{"version":"command-runtime.v2","profile":"process","executable":"/usr/bin/true","arguments":[],"working_directory":".","environment":[],"stdin_policy":"closed","close_initial_stdin":true,"timeout_milliseconds":1000,"output":{"inline_bytes":4096,"artifact_bytes":4096},"network":"disabled","credentials":"none","purpose":"test"}]}`)
	canonical, err := NormalizeCommandRuntimePayloadForAdapter(payload, adapter)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(canonical, []byte(`"arguments":[]`)) {
		t.Fatalf("zero argv omitted: %s", canonical)
	}
	input, second, err := normalizeCommandRuntimePayload(canonical)
	if err != nil || !bytes.Equal(canonical, second) {
		t.Fatalf("canonical process did not round-trip: %s %v", second, err)
	}
	if _, err := runner.NormalizeCommandRuntimeIntent(input.Commands[0]); err != nil {
		t.Fatalf("canonical process intent rejected: %v", err)
	}
}

func intPointer(value int) *int { return &value }

func TestCommandRuntimeDefaultShellDoesNotSelectHostForGuest(t *testing.T) {
	guest := commandruntimeadapter.SandboxedWorkspace("docker", "guest", strings.Repeat("a", 64))
	for _, adapter := range []commandruntimeadapter.Identity{guest, {}} {
		if _, err := NormalizeCommandRuntimePayloadForAdapter([]byte(`{"command":"echo ok"}`), adapter); err == nil {
			t.Fatal("simple form selected a host for an unbound/guest adapter")
		}
	}
	if strings.Contains(string(CommandRuntimeDefinitionForAdapter(guest).InputSchema), `"run_in_background"`) {
		t.Fatal("guest was offered native host shell form")
	}
}
