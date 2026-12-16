package application

import (
	"context"
	"errors"
	"maps"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

var errAgentPermissionChanged = errors.New("execution permission changed before tool admission")

// Initial preparation and a live mode switch share a single binding path.
// Keep the turn's input, memory, steering, tool results and durable ledger.
// Replace all derived grants together, never just the UI label or schema.
func (s *AgentRunner) bindAgentTurnCapabilities(ctx context.Context, turn domain.SupervisorTurn, ref llm.ModelRef,
	executionPermission domain.RunExecutionPermissionSnapshot, previous agentTurnCapabilities,
) (agentTurnCapabilities, error) {
	commandRuntime, err := s.supervisorCommandRuntimeTools(ctx, turn.Run.ID,
		executionPermission.Mode)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	agentCodeCapabilities, agentCodeAuthority, err :=
		s.supervisorAgentCodeCapabilities(ctx, turn, executionPermission)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	ownedFileWorkspace, err := runHasOwnedFileWorkspace(ctx, s.store, turn.Run.ID)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	codeIntelCapabilities, err := s.supervisorCodeIntelCapabilities(ctx, turn)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	mcpCapabilities, err := s.supervisorMCPCapabilities(ctx, turn, executionPermission)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	webEvidenceCapabilities, webEvidenceAuthority, err :=
		s.supervisorWebEvidenceCapabilities(ctx, turn, executionPermission)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	browserActionCapabilities, browserActionAuthority, err :=
		s.supervisorBrowserActionCapabilities(ctx, turn, executionPermission)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	standardCode, err := s.prepareStandardCodeSupervisor(ctx, turn, executionPermission,
		agentCodeCapabilities.Generation, agentCodeAuthority)
	if err != nil {
		return agentTurnCapabilities{}, err
	}
	standardCodeGuidance := ""
	if standardCode != nil {
		harness, err := s.router.HarnessProfile(ref)
		if err != nil {
			return agentTurnCapabilities{}, err
		}
		standardCode.initialStateRole = supervisorHostStateRole(harness.TransportProtocol)
		standardCode.initialStateText = standardCode.runtimeState()
		standardCodeGuidance = standardCode.Guidance()
	}
	previous.permission = executionPermission
	previous.standardCode, previous.guidance = standardCode, standardCodeGuidance
	options := &previous.options
	options.CommandRuntime, options.OwnedFileWorkspace = commandRuntime, ownedFileWorkspace
	options.AgentCode = supervisorAgentCodeTools{Capabilities: agentCodeCapabilities, Authority: agentCodeAuthority}
	options.CodeIntel = supervisorCodeIntelTools{Capabilities: codeIntelCapabilities, Authority: agentCodeAuthority}
	options.MCP = mcpCapabilities
	options.WebEvidence = supervisorWebEvidenceTools{Capabilities: webEvidenceCapabilities, Authority: webEvidenceAuthority}
	options.BrowserActions = supervisorBrowserActionTools{Capabilities: browserActionCapabilities, Authority: browserActionAuthority}
	return previous, nil
}

// A model call that has already started retains its advertised capabilities.
// Only a fresh request may see a newly confirmed permission and its tools.
func (s *AgentRunner) refreshAgentPermission(ctx context.Context, turn domain.SupervisorTurn,
	lease domain.RunExecutionLease, prepared *agentTurnPreparation, base *llm.ChatRequest,
) (bool, error) {
	if err := applyPendingThreadPermission(ctx, s.store, s.executionCapabilities.RuntimeAuthority, turn.Run.ID, lease); err != nil {
		return false, err
	}
	if err := s.requireSupervisorPermissionCurrent(ctx, prepared.tools.permission); !errors.Is(err, errAgentPermissionChanged) {
		return false, err
	}
	current, err := s.store.GetRunExecutionPermission(ctx, turn.Run.ID)
	if err != nil {
		return false, err
	}
	if err := requireSupervisorPermissionReady(s.executionCapabilities, current); err != nil {
		return false, err
	}
	next, err := s.bindAgentTurnCapabilities(ctx, turn, prepared.ref, current, prepared.tools)
	if err != nil {
		return false, err
	}
	base.Tools = supervisorStructuredToolSpecs(turn.Mode.Surface, turn.Mode.Phase, current.Mode, next.skillCandidateEnabled, s.debugTerminalEnabled, next.options)
	base.Metadata = maps.Clone(base.Metadata)
	base.Metadata["execution_permission_mode"] = string(current.Mode)
	base.Metadata["agent_code_tools_protocol"] = next.options.AgentCode.Capabilities.ProtocolVersion
	base.Metadata["agent_code_tools_generation"] = next.options.AgentCode.Capabilities.Generation
	prepared.tools = next
	return true, nil
}
