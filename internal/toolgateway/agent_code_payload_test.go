package toolgateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkspaceChangeHTMLIsStableAcrossGatewayAndStorage(t *testing.T) {
	html := strings.Repeat("<g>图</g>", 6000)
	for _, data := range []string{"", html, strings.Repeat("<>& ", MaxAgentCodeCreateBytes/4), `<svg data-marker='\u003c'>&</svg>`} {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(map[string]string{"version": AgentCodeRegistryVersion, "action": "create", "path": "demo.html", "content": data, "expected_sha256": "missing"}); err != nil {
			t.Fatal(err)
		}
		first, err := NormalizeSupervisorToolPayload(WorkspaceChangeTool, buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if len(first) > MaxAgentCodePayloadBytes {
			t.Fatalf("bounded input %d expanded to %d bytes", buf.Len(), len(first))
		}
		second, err := NormalizeSupervisorToolPayload(WorkspaceChangeTool, first)
		if err != nil || !bytes.Equal(first, second) {
			t.Fatalf("not stable at second validation: %v", err)
		}
		var payload WorkspaceChangePayload
		if json.Unmarshal(second, &payload) != nil || payload.Content != data {
			t.Fatal("HTML bytes changed")
		}
		wire, err := json.Marshal(payload)
		if err != nil || bytes.ContainsAny(wire, "<>&") {
			t.Fatal("external JSON lost HTML escaping")
		}
	}
}

func TestWorkspaceChangeJSONLineSeparators(t *testing.T) {
	// Construct wire JSON with literal UTF-8 separators, as emitted by a non-JS client.
	raw := `{"version":"` + AgentCodeRegistryVersion + `","action":"create","path":"demo.html","expected_sha256":"missing","content":"` +
		strings.Repeat("\u2028\u2029", 10500) + `\\u2028\\u2029\\` + "\u2028" + `\\\\` + "\u2029" + `"}`
	var original WorkspaceChangePayload
	if json.Unmarshal([]byte(raw), &original) != nil || len(original.Content) > MaxAgentCodeCreateBytes || len(raw) > MaxAgentCodePayloadBytes {
		t.Fatal("invalid fixture")
	}
	first, err := NormalizeSupervisorToolPayload(WorkspaceChangeTool, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	second, err := NormalizeSupervisorToolPayload(WorkspaceChangeTool, first)
	var decoded WorkspaceChangePayload
	if err != nil || !bytes.Equal(first, second) || json.Unmarshal(second, &decoded) != nil || decoded.Content != original.Content {
		t.Fatalf("unstable or changed file contents: %v", err)
	}
	wire, err := json.Marshal(decoded)
	if err != nil || bytes.ContainsAny(wire, "\u2028\u2029") {
		t.Fatal("external marshaling changed")
	}
}
