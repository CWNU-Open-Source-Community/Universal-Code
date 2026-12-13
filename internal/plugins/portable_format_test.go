package plugins

import (
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/agentpackages"
)

func TestPublicFormatDoesNotMutateInstalledReceipt(t *testing.T) {
	for _, format := range []string{"traverse-skill", agentpackages.FormatLegacySkill, agentpackages.FormatAgentSkill, agentpackages.FormatAgentPlugin} {
		snapshot := PortableSnapshot{Format: format}
		want := format
		if format == "traverse-skill" {
			want = "universal-code-skill"
		}
		if snapshot.PublicFormat() != want || snapshot.Format != format {
			t.Fatalf("unexpected projection for %s", format)
		}
	}
}
