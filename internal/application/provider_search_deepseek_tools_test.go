package application

import (
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestDeepSeekMessagesSupervisorColdToolListMakesNoRequests(t *testing.T) {
	f := newMessagesAutoFixture(t)
	runner := &AgentRunner{webEvidence: f.service}
	turn := domain.SupervisorTurn{
		Run:     domain.Run{ID: "run-msg", SessionID: "session-msg", Config: domain.RunConfig{ModelRoute: "code"}},
		Mission: domain.Mission{ID: "mission-msg", WorkspaceID: "workspace-msg"},
		Agent:   domain.AgentNode{ID: "agent-msg", Role: domain.AgentRoleRoot},
		Mode:    domain.RunModeSnapshot{Revision: 1, Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhaseDeliver, Profile: domain.ProfileCode, Scope: domain.Scope{WebAccessMode: domain.WebAccessFull}},
	}
	permission := domain.RunExecutionPermissionSnapshot{Revision: 1, Mode: domain.RunExecutionPermissionConservative}
	capability, authority, err := runner.supervisorWebEvidenceCapabilities(t.Context(), turn, permission)
	if err != nil || !capability.SearchAvailable || len(authority) == 0 {
		t.Fatalf("search tool capability=%+v err=%v", capability, err)
	}
	specs := supervisorStructuredToolSpecs(turn.Mode.Surface, turn.Mode.Phase, permission.Mode, false, false, supervisorToolOptions{WebEvidence: supervisorWebEvidenceTools{Capabilities: capability, Authority: authority}})
	found := false
	for _, s := range specs {
		if s.Name == string(toolgateway.WebSearchTool) {
			found = true
			break
		}
	}
	if !found || f.modelCalls != 0 || f.searchCalls != 0 {
		t.Fatalf("advertised web_search=%v model requests=%d SearXNG requests=%d", found, f.modelCalls, f.searchCalls)
	}
}
