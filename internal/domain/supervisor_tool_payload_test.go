package domain

import (
	"strings"
	"testing"
	"time"
)

func TestSupervisorToolPayloadLimit(t *testing.T) {
	for _, tc := range []struct {
		tool, action string
		limit        int
	}{
		{"workspace_change", "create", 256 * 1024},
		{"workspace_change", "replace", 256 * 1024},
		{"workspace_change", "propose_patch", 96 * 1024},
		{"workspace_change", "move", 96 * 1024},
		{"workspace_change", "propose_revert", 96 * 1024},
		{"workspace_apply", "create", 96 * 1024},
		{"command_runtime", "replace", 96 * 1024},
	} {
		t.Run(tc.tool+"/"+tc.action, func(t *testing.T) {
			// The ledger checks the encoded envelope. Individual tool schemas
			// are checked separately by the gateway before a durable write.
			prefix := `{"action":"` + tc.action + `","content":"界`
			payload := prefix + strings.Repeat("x", tc.limit-len(prefix)-2) + `"}`
			if got := SupervisorToolPayloadLimit(tc.tool, payload); got != tc.limit {
				t.Fatalf("payload limit = %d, want %d", got, tc.limit)
			}
			call := SupervisorToolCall{RunID: "run", AttemptID: "attempt", CallID: "call",
				Turn: 1, Round: 1, Position: 1, ModelAttempt: 1, ToolName: tc.tool,
				PayloadJSON: payload, AuthorityJSON: "{}", Status: SupervisorToolPending, CreatedAt: time.Now()}
			if err := call.Validate(); err != nil {
				t.Fatalf("rejected %d bytes: %v", len(payload), err)
			}
			call.PayloadJSON = strings.Replace(payload, "界", "界x", 1)
			if err := call.Validate(); err == nil {
				t.Fatal("accepted one byte over the limit")
			}
			call.PayloadJSON, call.AuthorityJSON = payload, ""
			if err := call.Validate(); err == nil {
				t.Fatal("accepted payload without durable authority")
			}
		})
	}
	for _, raw := range []string{`{"action":"create"`, `{"nested":{"action":"replace"}}`, `{"action":false}`} {
		if SupervisorToolPayloadLimit("workspace_change", raw) != MaxSupervisorToolPayloadBytes {
			t.Fatal("invalid or missing action received the whole-file allowance")
		}
	}
}
