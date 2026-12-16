package application

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentPatchDefaultsToOneExactMatchBeforePersistence(t *testing.T) {
	hash := strings.Repeat("a", 64)
	raw := json.RawMessage(`{"version":"agent-code-tools.v1","action":"propose_patch","path":"demo.html","expected_sha256":"` + hash + `","replacements":[{"old_text":"slot","new_text":"canvas"},{"old_text":"gap","new_text":" ","expected_occurrences":2}]}`)
	canonical, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, raw)
	if err != nil {
		t.Fatal(err)
	}
	var change toolgateway.WorkspaceChangePayload
	if err = json.Unmarshal(canonical, &change); err != nil || len(change.Replacements) != 2 || change.ExpectedSHA256 != hash || change.Replacements[0].ExpectedOccurrences != 1 || change.Replacements[1].ExpectedOccurrences != 2 {
		t.Fatalf("lost canonical patch: %s %v", canonical, err)
	}
	if again, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, canonical); err != nil || !bytes.Equal(again, canonical) {
		t.Fatal("canonical patch changed on replay")
	}
	if got, err := applyWorkspaceReplacements("gapslotgap", change.Replacements); err != nil || got != " canvas " {
		t.Fatalf("got %q %v", got, err)
	}
	for _, src := range []string{"gapgap", "gapslotslotgap", "slotgap"} {
		if partial, err := applyWorkspaceReplacements(src, change.Replacements); partial != "" || apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("ambiguous or missing text did not fail atomically: %q %v", partial, err)
		}
	}
}
