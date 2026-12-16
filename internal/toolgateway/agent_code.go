package toolgateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

const (
	AgentCodeRegistryVersion = "agent-code-tools.v1"
	MaxAgentCodePayloadBytes = 90 * 1024
	MaxFileWritePayloadBytes = domain.MaxSupervisorFileWriteBytes
	maxAgentCodePathRunes    = 512
	maxAgentCodeCursorRunes  = 8192
	maxAgentCodePatternRunes = 256
	maxAgentCodePatchRunes   = 32768

	WorkspaceListTool      ToolName = "workspace_list"
	WorkspaceReadTool      ToolName = "workspace_read"
	WorkspaceViewImageTool ToolName = "workspace_view_image"
	PresentTool            ToolName = "present"
	WorkspaceGlobTool      ToolName = "workspace_glob"
	WorkspaceGrepTool      ToolName = "workspace_grep"
	WorkspaceChangeTool    ToolName = "workspace_change"
	WorkspaceApplyTool     ToolName = "workspace_apply"
	WorkspaceDeleteTool    ToolName = "workspace_delete"
	GitHubEvidenceListTool ToolName = "github_review_evidence_list"
	GitHubEvidenceReadTool ToolName = "github_review_evidence_read"
)

type AgentCodeCapabilityContext struct {
	RunID                  string
	MissionID              string
	RootAgentID            string
	WorkspaceID            string
	RootFingerprint        string
	Surface                domain.ExecutionSurface
	Phase                  domain.ExecutionPhase
	Role                   domain.AgentRole
	Profile                domain.Profile
	PermissionMode         domain.RunExecutionPermissionMode
	PermissionSnapshotID   string
	PermissionGeneration   uint64
	PermissionRuntimeEpoch string
	RunAuthorizationFence  uint64
	ModeRevision           int64
	PermissionRevision     int64
	// UnavailableReason lets read-only product projections expose a complete,
	// deterministic registry when a legacy Run has no registered Workspace or
	// root Agent. Executable authority never carries this field.
	UnavailableReason string
}

type AgentCodeCapabilityTool struct {
	Name      ToolName    `json:"name"`
	Class     ActionClass `json:"class"`
	Source    string      `json:"source"`
	ReadOnly  bool        `json:"read_only"`
	Approval  string      `json:"approval"`
	Available bool        `json:"available"`
	Refusal   string      `json:"refusal_reason,omitempty"`
}

type AgentCodeCapabilitySnapshot struct {
	ProtocolVersion string                    `json:"protocol_version"`
	Generation      string                    `json:"generation"`
	Surface         string                    `json:"surface"`
	Phase           string                    `json:"phase"`
	Role            string                    `json:"role"`
	Profile         string                    `json:"profile"`
	PermissionMode  string                    `json:"permission_mode"`
	Tools           []AgentCodeCapabilityTool `json:"tools"`
}

func (s AgentCodeCapabilitySnapshot) VisibleDefinitions() []ToolDefinition {
	definitions := make([]ToolDefinition, 0, len(s.Tools))
	for _, item := range s.Tools {
		if !item.Available {
			continue
		}
		if definition, found := AgentCodeToolDefinition(item.Name); found {
			definitions = append(definitions, definition)
		}
	}
	return definitions
}

func AgentCodeCapabilities(scope AgentCodeCapabilityContext) AgentCodeCapabilitySnapshot {
	all := AgentCodeToolDefinitions()
	tools := make([]AgentCodeCapabilityTool, 0, len(all))
	for _, definition := range all {
		readOnly := definition.Class == ClassWorkspaceRead
		available := true
		reason := ""
		switch {
		case strings.TrimSpace(scope.UnavailableReason) != "":
			available, reason = false, strings.TrimSpace(scope.UnavailableReason)
		case scope.Surface != domain.ExecutionSurfaceCode:
			available, reason = false, "agent code tools are available only on the Code surface"
		case scope.Role != domain.AgentRoleRoot:
			available, reason = false, "agent code tools are not available to Specialist agents"
		case !readOnly && scope.Phase != domain.ExecutionPhaseDeliver:
			available, reason = false, "workspace mutations require the Deliver phase"
		case !readOnly && scope.Profile != domain.ProfileCode && scope.Profile != domain.ProfileScript:
			available, reason = false, "workspace mutations require the Code or Script profile"
		}
		approval := "automatic"
		if !readOnly {
			approval = "proposal_then_operator_review"
			if definition.Name == WorkspaceApplyTool {
				approval = "approved_proposal_only"
			}
			if scope.PermissionMode.IsApprovalMode() || (scope.PermissionMode == domain.RunExecutionPermissionFullAccess &&
				scope.PermissionGeneration != 0 && scope.PermissionRuntimeEpoch != "") {
				if definition.Name == WorkspaceChangeTool {
					approval = "operation_policy_then_existing_proposal"
				} else if definition.Name == WorkspaceApplyTool {
					approval = "authorized_proposal_only"
				}
			}
		}
		tools = append(tools, AgentCodeCapabilityTool{Name: definition.Name,
			Class: definition.Class, Source: AgentCodeRegistryVersion, ReadOnly: readOnly,
			Approval: approval, Available: available, Refusal: reason})
	}
	snapshot := AgentCodeCapabilitySnapshot{ProtocolVersion: AgentCodeRegistryVersion,
		Surface: string(scope.Surface), Phase: string(scope.Phase), Role: string(scope.Role),
		Profile: string(scope.Profile), PermissionMode: string(scope.PermissionMode), Tools: tools}
	snapshot.Generation = agentCodeCapabilityGeneration(scope, tools)
	return snapshot
}

func agentCodeCapabilityGeneration(scope AgentCodeCapabilityContext,
	tools []AgentCodeCapabilityTool,
) string {
	hash := sha256.New()
	parts := []string{AgentCodeRegistryVersion, scope.RunID, scope.MissionID, scope.RootAgentID,
		scope.WorkspaceID, scope.RootFingerprint, string(scope.Surface), string(scope.Phase),
		string(scope.Role), string(scope.Profile), string(scope.PermissionMode),
		fmt.Sprint(scope.ModeRevision), fmt.Sprint(scope.PermissionRevision),
		strings.TrimSpace(scope.UnavailableReason)}
	for _, item := range tools {
		parts = append(parts, string(item.Name), fmt.Sprint(item.Available), item.Refusal)
	}
	if scope.PermissionSnapshotID != "" {
		parts = append(parts, scope.PermissionSnapshotID,
			fmt.Sprint(scope.PermissionGeneration), scope.PermissionRuntimeEpoch)
	}
	if scope.PermissionMode.IsApprovalMode() && scope.PermissionSnapshotID != "" {
		parts = append(parts, fmt.Sprint(scope.RunAuthorizationFence))
	}
	for _, part := range parts {
		_, _ = fmt.Fprintf(hash, "%d:", len(part))
		_, _ = io.WriteString(hash, part)
		_, _ = io.WriteString(hash, "|")
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// AgentCodeCallAuthority is the durable, Go-issued authority snapshot attached
// to a provider tool call after its arguments have been normalized. It is not
// part of the provider-visible schema and cannot be supplied by the model.
type AgentCodeCallAuthority struct {
	Worker                 *AgentCodeWorkerAuthority         `json:"worker,omitempty"`
	ProtocolVersion        string                            `json:"protocol_version"`
	RunID                  string                            `json:"run_id"`
	MissionID              string                            `json:"mission_id"`
	RootAgentID            string                            `json:"root_agent_id"`
	SessionID              string                            `json:"session_id"`
	WorkspaceID            string                            `json:"workspace_id"`
	RootFingerprint        string                            `json:"root_fingerprint"`
	Surface                domain.ExecutionSurface           `json:"surface"`
	Phase                  domain.ExecutionPhase             `json:"phase"`
	Role                   domain.AgentRole                  `json:"role"`
	Profile                domain.Profile                    `json:"profile"`
	PermissionMode         domain.RunExecutionPermissionMode `json:"permission_mode"`
	PermissionSnapshotID   string                            `json:"permission_snapshot_id,omitempty"`
	PermissionGeneration   uint64                            `json:"permission_generation,omitempty"`
	PermissionRuntimeEpoch string                            `json:"permission_runtime_epoch,omitempty"`
	RunAuthorizationFence  uint64                            `json:"run_authorization_fence,omitempty"`
	ModeRevision           int64                             `json:"mode_revision"`
	PermissionRevision     int64                             `json:"permission_revision"`
	CapabilityGeneration   string                            `json:"capability_generation"`
}

type AgentCodeWorkerAuthority struct {
	AgentID   string `json:"agent_id"`
	AttemptID string `json:"attempt_id"`
	SessionID string `json:"session_id"`
}

func NewAgentCodeCallAuthority(scope AgentCodeCapabilityContext, sessionID string) (
	AgentCodeCallAuthority, error,
) {
	authority := AgentCodeCallAuthority{ProtocolVersion: AgentCodeRegistryVersion,
		RunID: scope.RunID, MissionID: scope.MissionID, RootAgentID: scope.RootAgentID,
		SessionID: sessionID, WorkspaceID: scope.WorkspaceID,
		RootFingerprint: scope.RootFingerprint, Surface: scope.Surface, Phase: scope.Phase,
		Role: scope.Role, Profile: scope.Profile, PermissionMode: scope.PermissionMode,
		PermissionSnapshotID:   scope.PermissionSnapshotID,
		PermissionGeneration:   scope.PermissionGeneration,
		PermissionRuntimeEpoch: scope.PermissionRuntimeEpoch,
		RunAuthorizationFence:  scope.RunAuthorizationFence,
		ModeRevision:           scope.ModeRevision, PermissionRevision: scope.PermissionRevision,
		CapabilityGeneration: AgentCodeCapabilities(scope).Generation}
	if err := authority.Validate(); err != nil {
		return AgentCodeCallAuthority{}, err
	}
	return authority, nil
}

func (a AgentCodeCallAuthority) Validate() error {
	for _, value := range []string{a.RunID, a.MissionID, a.RootAgentID, a.SessionID,
		a.WorkspaceID} {
		if !validAgentCodeIdentity(value) {
			return errors.New("agent code authority identities are invalid")
		}
	}
	if a.ProtocolVersion != AgentCodeRegistryVersion ||
		!validAgentCodeDigest(a.RootFingerprint, false) ||
		!validAgentCodeDigest(a.CapabilityGeneration, false) ||
		a.Surface != domain.ExecutionSurfaceCode || (a.Role != domain.AgentRoleRoot && a.Role != domain.AgentRoleSpecialist) ||
		!a.Phase.Valid() || !a.PermissionMode.Valid() || a.ModeRevision <= 0 ||
		a.PermissionRevision <= 0 {
		return errors.New("agent code authority scope is invalid")
	}
	if !validAgentCodeRuntimeBinding(a.PermissionMode, a.PermissionSnapshotID, a.PermissionGeneration, a.PermissionRuntimeEpoch, a.RunAuthorizationFence) ||
		(a.PermissionSnapshotID != "" && !validAgentCodeIdentity(a.PermissionSnapshotID)) ||
		(a.PermissionRuntimeEpoch != "" && !validAgentCodeIdentity(a.PermissionRuntimeEpoch)) {
		return errors.New("agent code runtime authority binding is invalid")
	}
	if _, err := domain.ParseProfile(string(a.Profile)); err != nil {
		return err
	}
	if (a.Worker == nil) != (a.Role == domain.AgentRoleRoot) || (a.Worker != nil && (!validAgentCodeIdentity(a.Worker.AgentID) || !validAgentCodeIdentity(a.Worker.AttemptID) || a.Worker.SessionID != a.SessionID || a.Worker.AgentID == a.RootAgentID)) {
		return errors.New("agent code worker authority is incomplete")
	}
	catalogueRole := a.Role
	if a.Worker != nil {
		catalogueRole = domain.AgentRoleRoot
	}
	expected := AgentCodeCapabilities(AgentCodeCapabilityContext{RunID: a.RunID,
		MissionID: a.MissionID, RootAgentID: a.RootAgentID, WorkspaceID: a.WorkspaceID,
		RootFingerprint: a.RootFingerprint, Surface: a.Surface, Phase: a.Phase,
		Role: catalogueRole, Profile: a.Profile, PermissionMode: a.PermissionMode,
		PermissionSnapshotID:   a.PermissionSnapshotID,
		PermissionGeneration:   a.PermissionGeneration,
		PermissionRuntimeEpoch: a.PermissionRuntimeEpoch,
		RunAuthorizationFence:  a.RunAuthorizationFence,
		ModeRevision:           a.ModeRevision, PermissionRevision: a.PermissionRevision})
	if expected.Generation != a.CapabilityGeneration {
		return errors.New("agent code authority capability generation is invalid")
	}
	return nil
}

func validAgentCodeRuntimeBinding(mode domain.RunExecutionPermissionMode, snapshot string, generation uint64, epoch string, fence uint64) bool {
	if snapshot == "" {
		return generation == 0 && epoch == "" && fence == 0
	}
	if !validAgentCodeIdentity(snapshot) || (epoch != "" && !validAgentCodeIdentity(epoch)) {
		return false
	}
	if !mode.IsApprovalMode() {
		return generation != 0 && epoch != "" && fence == 0
	}
	return (generation == 0 || epoch != "") && (mode != domain.RunExecutionPermissionFull || generation != 0) &&
		((epoch == "" && fence == 0) || (epoch != "" && fence != 0))
}

func EncodeAgentCodeCallAuthority(authority AgentCodeCallAuthority) (json.RawMessage, error) {
	if err := authority.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(authority)
}

func DecodeAgentCodeCallAuthority(raw json.RawMessage) (AgentCodeCallAuthority, error) {
	var authority AgentCodeCallAuthority
	if len(raw) == 0 || len(raw) > 4096 || !utf8.Valid(raw) {
		return AgentCodeCallAuthority{}, errors.New("agent code authority must be bounded UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&authority); err != nil {
		return AgentCodeCallAuthority{}, errors.New("agent code authority does not match its schema")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return AgentCodeCallAuthority{}, errors.New("agent code authority contains trailing data")
	}
	if err := authority.Validate(); err != nil {
		return AgentCodeCallAuthority{}, err
	}
	return authority, nil
}

var agentCodeDefinitions = []ToolDefinition{
	officeDocumentDefinition,
	{Name: PresentTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Present existing workspace files to the user as the deliverables for this turn. Pass their exact relative paths, including files that were not edited in this turn. The chat retains links in the order supplied.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["paths"],"properties":{"paths":{"type":"array","minItems":1,"maxItems":16,"uniqueItems":true,"items":{"type":"string","minLength":1,"maxLength":512}}}}`)},
	{Name: WorkspaceViewImageTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "View one PNG, JPEG, or WebP image from a slash-separated workspace-relative path. Returns a saved image receipt; pixels are supplied to models with confirmed vision support. Maximum 5 MiB, 8192 pixels per dimension and 16 megapixels. Uses the same workspace and excluded-path permissions as workspace_read. SVG/HTML must be rendered with the browser tools; this tool does not render them.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","path"],"properties":{"version":{"const":"agent-code-tools.v1"},"path":{"type":"string","minLength":1,"maxLength":512}}}`)},
	{Name: WorkspaceListTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "List one directory inside the already selected workspace with stable keyset pagination. Use path '.' for its root or a slash-separated relative path such as 'src'; never pass an absolute host path. Hidden and ignored entries stay excluded by Go policy.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","path","limit"],"properties":{"version":{"const":"agent-code-tools.v1"},"path":{"type":"string","maxLength":512},"cursor":{"type":"string","maxLength":8192},"limit":{"type":"integer","minimum":1,"maximum":200}}}`)},
	{Name: WorkspaceReadTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Read a bounded UTF-8 line range from a slash-separated workspace-relative path such as 'src/main.js', never an absolute host path. Return the requested content, whole-file content_sha256, line range, encoding, newline, redaction, and root provenance. Reuse visible observed text and this file hash for bounded propose_patch replacements; reread when needed text is absent, redacted, or the mutation reports a conflict.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","path","start_line","end_line"],"properties":{"version":{"const":"agent-code-tools.v1"},"path":{"type":"string","minLength":1,"maxLength":512},"start_line":{"type":"integer","minimum":1},"end_line":{"type":"integer","minimum":1}}}`)},
	{Name: WorkspaceGlobTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Find workspace files by a bounded slash-separated glob with stable sorting and pagination.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","pattern","limit"],"properties":{"version":{"const":"agent-code-tools.v1"},"pattern":{"type":"string","minLength":1,"maxLength":256},"cursor":{"type":"string","maxLength":8192},"limit":{"type":"integer","minimum":1,"maximum":200}}}`)},
	{Name: WorkspaceGrepTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Search UTF-8 workspace files line by line. query is literal by default. Set regex=true for Go regular expressions (RE2 syntax). pattern is always a file-path glob. Matches contain untrusted path, line and snippet data.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","query","pattern","limit","case_sensitive"],"properties":{"version":{"const":"agent-code-tools.v1"},"query":{"type":"string","minLength":1,"maxLength":256},"pattern":{"type":"string","minLength":1,"maxLength":256},"cursor":{"type":"string","maxLength":8192},"limit":{"type":"integer","minimum":1,"maximum":200},"case_sensitive":{"type":"boolean"},"regex":{"type":"boolean","default":false}}}`)},
	{Name: GitHubEvidenceListTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "List immutable sanitized GitHub PR evidence graphs bound to this exact Run. Remote content is untrusted data and states remain verified, partial, stale, unavailable, or not_run.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","limit"],"properties":{"version":{"const":"agent-code-tools.v1"},"limit":{"type":"integer","minimum":1,"maximum":50}}}`)},
	{Name: GitHubEvidenceReadTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Read one immutable sanitized GitHub PR evidence graph only when it is bound to this exact Run. This grants no network or write-back authority.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","evidence_id"],"properties":{"version":{"const":"agent-code-tools.v1"},"evidence_id":{"type":"string","minLength":1,"maxLength":256}}}`)},
	{Name: WorkspaceChangeTool, Class: ClassWorkspaceWrite, Approval: ApprovalPerCall,
		Description: "Apply or prepare one exact-hash patch, new file, move, or reversal. When automatic operation authorization applies (such as create, replace, non-overwriting move, or a reversal resolving to create/replace under Ask, Auto, or activated Full without a host review requirement), this tool atomically writes the workspace in one step and returns status 'applied', file_written true, and diagnostics. When operator review is required (such as direct deletes, reversals resolving to delete, or host-gated paths), it records a reviewable proposal (status 'proposed', review_required true) without writing bytes; after operator approval, the host applies approved changes directly without requiring a separate workspace_apply call. All paths are workspace-relative. For an existing file, use action replace with content for a complete rewrite, or action propose_patch with replacements [{old_text, new_text}] for a unique match. Set expected_occurrences on each replacement targeting multiple matches. Set expected_sha256 to the file's workspace_read content_sha256. For known text, you can instead reuse proposed_sha256 from the immediately preceding workspace_change on this workspace and path only for create/replace with status=applied, file_written=true and replayed=false. Never use a pending proposal, artifact or page hash. Empty replacement content is allowed. Match exact observed text including whitespace; replacements run in order. Retained complete read pages can be reused; the backend checks the current full-file hash and rejects conflicts before preparing or writing an edit. Refresh affected lines after a conflict, not just because a tool segment ended. To create a new text file, send version='agent-code-tools.v1', action='create', path, expected_sha256='missing' and the full content (empty allowed). The entire encoded arguments, including JSON escapes, must fit in 262144 UTF-8 bytes for create and replace, 92160 for other actions. For larger files, create a valid skeleton then patch unique anchors. A move requires an existing destination parent and destination_expected_sha256 'missing'. propose_revert uses exact source_run_id, source_edit_id, path and applied source hash. Non-delete results include apply_arguments for compatibility; check status and file_written to confirm whether bytes were written. A reversed creation requires separately confirmed workspace_delete apply.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"x-maxBytes":262144,"required":["version","action","path","expected_sha256"],"properties":{"version":{"const":"agent-code-tools.v1"},"action":{"enum":["propose_patch","replace","create","move","propose_revert"]},"path":{"type":"string","minLength":1,"maxLength":512},"expected_sha256":{"type":"string","minLength":7,"maxLength":64,"pattern":"^(missing|[0-9a-f]{64})$"},"content":{"type":"string","maxLength":262144,"description":"Required for create or replace. Send the complete text. All encoded arguments together must fit in 262144 UTF-8 bytes. Empty content is allowed. Replace an existing file only with its exact whole-file hash. Patch uses replacements instead of content."},"destination_path":{"type":"string","minLength":1,"maxLength":512},"destination_expected_sha256":{"type":"string","minLength":7,"maxLength":64},"replacements":{"type":"array","minItems":1,"maxItems":64,"items":{"type":"object","additionalProperties":false,"required":["old_text","new_text"],"properties":{"old_text":{"type":"string","minLength":1,"maxLength":32768},"new_text":{"type":"string","maxLength":32768},"expected_occurrences":{"type":"integer","minimum":1,"maximum":1024,"default":1,"description":"Exact number of matches. Omit only for one unique match."}}},"description":"Required for propose_patch. Apply in order to exact observed text. Use the exact whole-file hash as expected_sha256. A page hash or artifact hash is not a file hash."},"source_run_id":{"type":"string","minLength":1,"maxLength":256},"source_edit_id":{"type":"string","minLength":1,"maxLength":256}},"oneOf":[{"properties":{"action":{"const":"replace"},"expected_sha256":{"pattern":"^[0-9a-f]{64}$"}},"required":["content"],"allOf":[{"not":{"required":["destination_path"]}},{"not":{"required":["destination_expected_sha256"]}},{"not":{"required":["replacements"]}},{"not":{"required":["source_run_id"]}},{"not":{"required":["source_edit_id"]}}]},{"properties":{"action":{"const":"propose_patch"},"expected_sha256":{"pattern":"^[0-9a-f]{64}$"}},"required":["replacements"],"allOf":[{"not":{"required":["content"]}},{"not":{"required":["destination_path"]}},{"not":{"required":["destination_expected_sha256"]}},{"not":{"required":["source_run_id"]}},{"not":{"required":["source_edit_id"]}}]},{"properties":{"action":{"const":"create"},"expected_sha256":{"const":"missing"}},"required":["content"],"allOf":[{"not":{"required":["destination_path"]}},{"not":{"required":["destination_expected_sha256"]}},{"not":{"required":["replacements"]}},{"not":{"required":["source_run_id"]}},{"not":{"required":["source_edit_id"]}}]},{"properties":{"action":{"const":"move"},"expected_sha256":{"pattern":"^[0-9a-f]{64}$"},"destination_expected_sha256":{"const":"missing"}},"required":["destination_path","destination_expected_sha256"],"allOf":[{"not":{"required":["content"]}},{"not":{"required":["replacements"]}},{"not":{"required":["source_run_id"]}},{"not":{"required":["source_edit_id"]}}]},{"properties":{"action":{"const":"propose_revert"}},"required":["source_run_id","source_edit_id"],"allOf":[{"not":{"required":["content"]}},{"not":{"required":["destination_path"]}},{"not":{"required":["destination_expected_sha256"]}},{"not":{"required":["replacements"]}}]}]}`)},
	{Name: WorkspaceApplyTool, Class: ClassWorkspaceWrite, Approval: ApprovalPerCall,
		Description: "Apply one exact-hash patch, create, or non-overwriting move proposal with a durable compare-and-swap receipt (retained for compatibility and recovery when an edit is still status 'approved'; automatically authorized workspace_change calls already apply in one step, and operator-approved edits are applied directly by the host; calling workspace_apply on an already-applied edit replays idempotently with file_written false). The proposal must have operator approval or a current recorded automatic authorization for create/replace/move; expected_action replace and the legacy propose_patch alias both mean an existing-file replacement. The diagnostics field reports bounded feedback for the applied document hash from one ready language server; pending, unavailable or timeout does not undo the write and is not a clean diagnostic result. Use code_diagnostics for follow-up evidence.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","edit_id","expected_action","expected_original_sha256","expected_proposed_sha256"],"properties":{"version":{"const":"agent-code-tools.v1"},"edit_id":{"type":"string","minLength":1,"maxLength":256},"expected_action":{"enum":["propose_patch","replace","create","move"]},"expected_original_sha256":{"type":"string","minLength":7,"maxLength":64},"expected_proposed_sha256":{"type":"string","minLength":7,"maxLength":64}}}`)},
	{Name: WorkspaceDeleteTool, Class: ClassWorkspaceWrite, Approval: ApprovalPerCall,
		Description: "Separately propose or apply deletion of one exact path and hash. The confirmation path must exactly repeat the target.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["version","action","path","expected_sha256","confirm_path"],"properties":{"version":{"const":"agent-code-tools.v1"},"action":{"enum":["propose","apply"]},"path":{"type":"string","minLength":1,"maxLength":512},"expected_sha256":{"type":"string","minLength":64,"maxLength":64},"confirm_path":{"type":"string","minLength":1,"maxLength":512},"edit_id":{"type":"string","maxLength":256}}}`)},
}

func AgentCodeToolDefinitions() []ToolDefinition {
	out := make([]ToolDefinition, len(agentCodeDefinitions))
	for index, definition := range agentCodeDefinitions {
		definition.InputSchema = append(json.RawMessage(nil), definition.InputSchema...)
		out[index] = definition
	}
	return out
}

func AgentCodeToolDefinition(name ToolName) (ToolDefinition, bool) {
	for _, definition := range agentCodeDefinitions {
		if definition.Name == name {
			definition.InputSchema = append(json.RawMessage(nil), definition.InputSchema...)
			return definition, true
		}
	}
	return ToolDefinition{}, false
}

type WorkspaceListPayload struct {
	Version string `json:"version"`
	Path    string `json:"path"`
	Cursor  string `json:"cursor,omitempty"`
	Limit   int    `json:"limit"`
}

type WorkspaceReadPayload struct {
	Version   string `json:"version"`
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

type WorkspaceViewImagePayload struct {
	Version string `json:"version"`
	Path    string `json:"path"`
}

type PresentPayload struct {
	Paths []string `json:"paths"`
}

type WorkspaceGlobPayload struct {
	Version string `json:"version"`
	Pattern string `json:"pattern"`
	Cursor  string `json:"cursor,omitempty"`
	Limit   int    `json:"limit"`
}

type WorkspaceGrepPayload struct {
	Version       string `json:"version"`
	Query         string `json:"query"`
	Pattern       string `json:"pattern"`
	Cursor        string `json:"cursor,omitempty"`
	Limit         int    `json:"limit"`
	CaseSensitive bool   `json:"case_sensitive"`
	Regex         bool   `json:"regex,omitempty"`
}

type WorkspaceReplacement struct {
	OldText             string `json:"old_text"`
	NewText             string `json:"new_text"`
	ExpectedOccurrences int    `json:"expected_occurrences"`
}

type WorkspaceChangePayload struct {
	Version                   string                 `json:"version"`
	Action                    string                 `json:"action"`
	Path                      string                 `json:"path"`
	ExpectedSHA256            string                 `json:"expected_sha256"`
	Content                   string                 `json:"content,omitempty"`
	DestinationPath           string                 `json:"destination_path,omitempty"`
	DestinationExpectedSHA256 string                 `json:"destination_expected_sha256,omitempty"`
	Replacements              []WorkspaceReplacement `json:"replacements,omitempty"`
	SourceRunID               string                 `json:"source_run_id,omitempty"`
	SourceEditID              string                 `json:"source_edit_id,omitempty"`
}

// Whole-file actions require a present content field even for an empty file.
// Keep that distinction when normalized arguments are stored and replayed.
func (value WorkspaceChangePayload) MarshalJSON() ([]byte, error) {
	return json.Marshal(value.jsonFields())
}

func (value WorkspaceChangePayload) jsonFields() any {
	type payload WorkspaceChangePayload
	var content *string
	if value.Action == "create" || value.Action == "replace" || value.Content != "" {
		content = &value.Content
	}
	return struct {
		payload
		Content *string `json:"content,omitempty"`
	}{payload(value), content}
}

type WorkspaceApplyPayload struct {
	Version                string `json:"version"`
	EditID                 string `json:"edit_id"`
	ExpectedAction         string `json:"expected_action"`
	ExpectedOriginalSHA256 string `json:"expected_original_sha256"`
	ExpectedProposedSHA256 string `json:"expected_proposed_sha256"`
}

type WorkspaceDeletePayload struct {
	Version        string `json:"version"`
	Action         string `json:"action"`
	Path           string `json:"path"`
	ExpectedSHA256 string `json:"expected_sha256"`
	ConfirmPath    string `json:"confirm_path"`
	EditID         string `json:"edit_id,omitempty"`
}

type GitHubEvidenceListPayload struct {
	Version string `json:"version"`
	Limit   int    `json:"limit"`
}

type GitHubEvidenceReadPayload struct {
	Version    string `json:"version"`
	EvidenceID string `json:"evidence_id"`
}

func NormalizeAgentCodePayload(name ToolName, payload json.RawMessage) (json.RawMessage, error) {
	switch name {
	case RunCodeTool:
		input, err := decodeRunCode(payload)
		if err != nil {
			return nil, err
		}
		return marshalAgentCodePayload(input)
	case OfficeDocumentTool:
		return normalizeOfficeDocument(payload)
	case PresentTool:
		var value PresentPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if err := domain.ValidatePresentedFiles(value.Paths); err != nil {
			return nil, err
		}
		return marshalAgentCodePayload(value)
	case WorkspaceViewImageTool:
		var value WorkspaceViewImagePayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion || !validAgentCodePathArgument(value.Path, maxAgentCodePathRunes, false) {
			return nil, errors.New("workspace image payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceListTool:
		var value WorkspaceListPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion ||
			!validAgentCodePathArgument(value.Path, maxAgentCodePathRunes, true) ||
			!validAgentCodeText(value.Cursor, maxAgentCodeCursorRunes, true) ||
			value.Limit <= 0 || value.Limit > 200 {
			return nil, errors.New("workspace list payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceReadTool:
		var value WorkspaceReadPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion ||
			!validAgentCodePathArgument(value.Path, maxAgentCodePathRunes, false) || value.StartLine <= 0 ||
			value.EndLine < value.StartLine || value.EndLine-value.StartLine >= 2000 {
			return nil, errors.New("workspace read payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceGlobTool:
		var value WorkspaceGlobPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion ||
			!validAgentCodePathArgument(value.Pattern, maxAgentCodePatternRunes, false) ||
			!validAgentCodeText(value.Cursor, maxAgentCodeCursorRunes, true) ||
			value.Limit <= 0 || value.Limit > 200 {
			return nil, errors.New("workspace glob payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceGrepTool:
		var value WorkspaceGrepPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion ||
			!validAgentCodeText(value.Query, maxAgentCodePatternRunes, false) ||
			!validAgentCodePathArgument(value.Pattern, maxAgentCodePatternRunes, false) ||
			!validAgentCodeText(value.Cursor, maxAgentCodeCursorRunes, true) ||
			value.Limit <= 0 || value.Limit > 200 {
			return nil, errors.New("workspace grep payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceChangeTool:
		var value WorkspaceChangePayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(payload, &fields); err != nil {
			return nil, err
		}
		for field := range fields {
			allowed := false
			switch field {
			case "version", "action", "path", "expected_sha256":
				allowed = true
			case "content":
				allowed = value.Action == "create" || value.Action == "replace"
			case "replacements":
				allowed = value.Action == "propose_patch"
			case "destination_path", "destination_expected_sha256":
				allowed = value.Action == "move"
			case "source_run_id", "source_edit_id":
				allowed = value.Action == "propose_revert"
			}
			if !allowed {
				return nil, fmt.Errorf("workspace %s action does not accept field %s", value.Action, field)
			}
		}
		if value.Action == "create" || value.Action == "replace" {
			var content *string
			if raw, present := fields["content"]; !present || json.Unmarshal(raw, &content) != nil || content == nil {
				return nil, inputFeedback("Create and replace require content as a string. Empty content is allowed.")
			}
		}
		if value.Action == "propose_patch" {
			if err := completeWorkspaceReplacements(fields["replacements"], value.Replacements); err != nil {
				return nil, err
			}
		}
		if err := normalizeWorkspaceChangePayload(&value); err != nil {
			return nil, err
		}
		return marshalAgentCodePayload(value)
	case WorkspaceApplyTool:
		var value WorkspaceApplyPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		validAction := value.ExpectedAction == "propose_patch" || value.ExpectedAction == "replace" ||
			value.ExpectedAction == "create" || value.ExpectedAction == "move"
		validOriginalHash := validAgentCodeDigest(value.ExpectedOriginalSHA256, false)
		validProposedHash := validAgentCodeDigest(value.ExpectedProposedSHA256, false)
		if value.ExpectedAction == "create" {
			validOriginalHash = value.ExpectedOriginalSHA256 == "missing"
		} else if value.ExpectedAction == "move" {
			validProposedHash = value.ExpectedProposedSHA256 == "missing"
		}
		if value.Version != AgentCodeRegistryVersion || !validAgentCodeIdentity(value.EditID) ||
			!validOriginalHash || !validProposedHash || !validAction {
			return nil, errors.New("workspace apply payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case WorkspaceDeleteTool:
		var value WorkspaceDeletePayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion ||
			!validAgentCodePathArgument(value.Path, maxAgentCodePathRunes, false) ||
			value.ConfirmPath != value.Path || !validAgentCodeDigest(value.ExpectedSHA256, false) ||
			(value.Action != "propose" && value.Action != "apply") ||
			(value.Action == "propose" && value.EditID != "") ||
			(value.Action == "apply" && !validAgentCodeIdentity(value.EditID)) {
			return nil, errors.New("workspace delete payload requires an exact path confirmation")
		}
		return marshalAgentCodePayload(value)
	case GitHubEvidenceListTool:
		var value GitHubEvidenceListPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion || value.Limit <= 0 || value.Limit > 50 {
			return nil, errors.New("GitHub review evidence list payload is invalid")
		}
		return marshalAgentCodePayload(value)
	case GitHubEvidenceReadTool:
		var value GitHubEvidenceReadPayload
		if err := decodeStrictAgentCodePayload(payload, &value); err != nil {
			return nil, err
		}
		if value.Version != AgentCodeRegistryVersion || !validAgentCodeIdentity(value.EvidenceID) {
			return nil, errors.New("GitHub review evidence read payload is invalid")
		}
		return marshalAgentCodePayload(value)
	default:
		return nil, fmt.Errorf("unsupported agent code tool %q", name)
	}
}

// JSON permits these UTF-8 separators. encoding/json always escapes them
// for JavaScript safety, even with HTML escaping off. Match paired backslashes
// first so file contents such as the literal "\u2028" stay byte-for-byte intact.
var fileJSONEscapes = strings.NewReplacer(`\\`, `\\`, `\u2028`, "\u2028", `\u2029`, "\u2029")

// A single-file write has one bounded body. Other changes (including
// replacements lists) and child tasks keep their separate, smaller limits.
func (change WorkspaceChangePayload) payloadLimit() int {
	if change.Action == "create" || change.Action == "replace" {
		return MaxFileWritePayloadBytes
	}
	return MaxAgentCodePayloadBytes
}

func marshalAgentCodePayload(value any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	change, fileChange := value.(WorkspaceChangePayload)
	if fileChange {
		// This JSON goes back through the same decoder before execution.
		// Escaping every HTML delimiter can triple a valid SVG's size.
		// Keep the external MarshalJSON representation unchanged.
		value = change.jsonFields()
		enc.SetEscapeHTML(false)
	}
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	canonical := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	if fileChange && bytes.Contains(canonical, []byte(`\u202`)) {
		canonical = []byte(fileJSONEscapes.Replace(string(canonical)))
	}
	if limit := change.payloadLimit(); len(canonical) > limit {
		return nil, inputFeedback(fmt.Sprintf("The normalized arguments exceed %d UTF-8 bytes. Reduce the request size.", limit))
	}
	if redact.String(string(canonical)) != string(canonical) {
		return nil, inputFeedback("The arguments contain secret-like material. Omit credentials.")
	}
	return canonical, nil
}

// Resolve omissions only at the JSON boundary. The persisted command and the
// actual edit engine always require an exact positive count. An omitted or
// null replacement body must never be mistaken for an explicit deletion.
func completeWorkspaceReplacements(raw json.RawMessage, replacements []WorkspaceReplacement) error {
	if len(replacements) == 0 || len(replacements) > 64 {
		return errors.New("workspace patch payload is invalid")
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) != len(replacements) {
		return errors.New("workspace patch replacements must be objects")
	}
	for i, fields := range items {
		for k := range fields {
			switch k {
			case "old_text", "new_text", "expected_occurrences":
			default:
				return inputFeedback(fmt.Sprintf("replacements[%d] has an unknown field.", i))
			}
		}
		if _, ok := structuredPayloadField(fields, "old_text"); !ok {
			return inputFeedback(fmt.Sprintf("replacements[%d].old_text must be a nonempty string.", i))
		}
		if _, ok := structuredPayloadField(fields, "new_text"); !ok {
			return inputFeedback(fmt.Sprintf("replacements[%d].new_text must be a string. Use an empty string only to delete matched text.", i))
		}
		if present, nonNull := structuredPayloadField(fields, "expected_occurrences"); !present {
			replacements[i].ExpectedOccurrences = 1
		} else if !nonNull {
			return inputFeedback(fmt.Sprintf("replacements[%d].expected_occurrences must be a positive integer when supplied.", i))
		}
	}
	return nil
}

func normalizeWorkspaceChangePayload(value *WorkspaceChangePayload) error {
	if value == nil || value.Version != AgentCodeRegistryVersion ||
		!validAgentCodePathArgument(value.Path, maxAgentCodePathRunes, false) ||
		!validAgentCodeDigest(value.ExpectedSHA256, true) {
		return errors.New("workspace change payload is invalid")
	}
	if value.Action != "propose_revert" && (value.SourceRunID != "" || value.SourceEditID != "") {
		return errors.New("workspace source identities require the revert action")
	}
	switch value.Action {
	case "propose_revert":
		if !validAgentCodeIdentity(value.SourceRunID) || !validAgentCodeIdentity(value.SourceEditID) ||
			value.Content != "" || value.DestinationPath != "" || value.DestinationExpectedSHA256 != "" ||
			len(value.Replacements) != 0 {
			return errors.New("workspace revert source coordinates are invalid")
		}
	case "propose_patch":
		if value.ExpectedSHA256 == "missing" || value.Content != "" || value.DestinationPath != "" ||
			value.DestinationExpectedSHA256 != "" || len(value.Replacements) == 0 ||
			len(value.Replacements) > 64 {
			return errors.New("workspace patch payload is invalid")
		}
		for index, replacement := range value.Replacements {
			if replacement.ExpectedOccurrences <= 0 || replacement.ExpectedOccurrences > 1024 {
				return inputFeedback(fmt.Sprintf(`replacements[%d].expected_occurrences must be an integer from 1 to 1024. Put the count inside each replacement, before new_text. For a unique observed anchor use "replacements":[{"old_text":"...","expected_occurrences":1,"new_text":"..."}].`, index))
			}
			if !validAgentCodeContent(replacement.OldText, maxAgentCodePatchRunes, false) {
				return inputFeedback(fmt.Sprintf("replacements[%d].old_text must be nonempty UTF-8 text of at most %d characters without NUL.", index, maxAgentCodePatchRunes))
			}
			if !validAgentCodeContent(replacement.NewText, maxAgentCodePatchRunes, true) {
				return inputFeedback(fmt.Sprintf("replacements[%d].new_text must be UTF-8 text of at most %d characters without NUL. Empty text is allowed.", index, maxAgentCodePatchRunes))
			}
			if containsRedactableAgentCodeText(replacement.OldText) || containsRedactableAgentCodeText(replacement.NewText) {
				return inputFeedback(fmt.Sprintf("replacements[%d] contains credential-shaped text that cannot be persisted.", index))
			}
		}
	case "create", "replace":
		validSource := value.ExpectedSHA256 == "missing"
		if value.Action == "replace" {
			validSource = validAgentCodeDigest(value.ExpectedSHA256, false)
		}
		if !validSource {
			return inputFeedback("Create requires expected_sha256='missing'. Replace requires the current whole-file content_sha256.")
		}
		// Source content is already bounded by the encoded request. Recheck
		// after canonicalization, when escaping or defaults can add bytes.
		if containsRedactableAgentCodeText(value.Content) {
			return inputFeedback("The content field contains secret-like material. Omit credentials.")
		}
		if value.DestinationPath != "" || value.DestinationExpectedSHA256 != "" || len(value.Replacements) != 0 ||
			!validAgentCodeContent(value.Content, MaxFileWritePayloadBytes, true) {
			return fmt.Errorf("workspace %s payload is invalid", value.Action)
		}
	case "move":
		if value.ExpectedSHA256 == "missing" || value.Content != "" || len(value.Replacements) != 0 ||
			!validAgentCodePathArgument(value.DestinationPath, maxAgentCodePathRunes, false) ||
			value.DestinationPath == value.Path ||
			value.DestinationExpectedSHA256 != "missing" {
			return errors.New("workspace move payload is invalid")
		}
	default:
		return errors.New("workspace change action is invalid")
	}
	return nil
}

// Agent-code arguments are normalized before the Supervisor completion and
// call ledger are persisted. Rejecting secret-shaped mutation text here keeps
// raw credentials out of events, durable arguments, and approval previews.
// Workspace reads are independently redacted before they reach the model.
func containsRedactableAgentCodeText(value string) bool {
	return redact.String(value) != value
}

func validAgentCodeText(value string, maxRunes int, allowEmpty bool) bool {
	if maxRunes <= 0 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) ||
		utf8.RuneCountInString(value) > maxRunes || value != strings.TrimSpace(value) {
		return false
	}
	return allowEmpty || value != ""
}

func validAgentCodePathArgument(value string, maxRunes int, allowEmpty bool) bool {
	return validAgentCodeContent(value, maxRunes, allowEmpty) && !strings.ContainsFunc(value, unicode.IsControl)
}

func validAgentCodeContent(value string, maxRunes int, allowEmpty bool) bool {
	if maxRunes <= 0 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) ||
		utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	return allowEmpty || value != ""
}

func decodeStrictAgentCodePayload(payload json.RawMessage, target any) error {
	limit := MaxAgentCodePayloadBytes
	change, isChange := target.(*WorkspaceChangePayload)
	if isChange {
		limit = MaxFileWritePayloadBytes
	}
	if len(payload) > limit {
		return inputFeedback(fmt.Sprintf("The encoded arguments exceed %d UTF-8 bytes. Reduce the request size.", limit))
	}
	if len(payload) == 0 || !utf8.Valid(payload) {
		return errors.New("agent code tool payload must be bounded UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("agent code tool payload does not match its schema")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("agent code tool payload contains trailing data")
	}
	if isChange && len(payload) > change.payloadLimit() {
		return inputFeedback(fmt.Sprintf("The encoded arguments exceed %d UTF-8 bytes. Reduce the request size.", change.payloadLimit()))
	}
	return nil
}

func validAgentCodeIdentity(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && utf8.ValidString(value) &&
		len([]rune(value)) <= MaxToolIdentityRunes && !strings.ContainsRune(value, 0)
}

func validAgentCodeDigest(value string, allowMissing bool) bool {
	if allowMissing && value == "missing" {
		return true
	}
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

type AgentCodeExecutionScope struct {
	AgentID                string
	AgentAttemptID         string
	SpecialistToolCallID   string
	InvocationID           string
	SupervisorToolCallID   string
	OperationKey           string
	RunID                  string
	MissionID              string
	RootAgentID            string
	SessionID              string
	WorkspaceID            string
	SourceWorkspaceID      string
	WorkspaceRoot          string
	RootFingerprint        string
	Surface                domain.ExecutionSurface
	Phase                  domain.ExecutionPhase
	Role                   domain.AgentRole
	Profile                domain.Profile
	PermissionMode         domain.RunExecutionPermissionMode
	PermissionSnapshotID   string
	PermissionGeneration   uint64
	PermissionRuntimeEpoch string
	RunAuthorizationFence  uint64
	ModeRevision           int64
	PermissionRevision     int64
	CapabilityGeneration   string
	LeaseID                string
	LeaseGeneration        int64
	RequestedBy            string
	PolicyDecision         Decision
}

func (s AgentCodeExecutionScope) ActorID() string {
	if s.AgentID != "" {
		return s.AgentID
	}
	return s.RootAgentID
}

func (s AgentCodeExecutionScope) ControlWorkspaceID() string {
	if s.SourceWorkspaceID != "" {
		return s.SourceWorkspaceID
	}
	return s.WorkspaceID
}

// CheckpointInvocationID identifies the durable Supervisor call whose attempt
// owns the mutation. InvocationID remains the separate gateway budget charge.
func (s AgentCodeExecutionScope) CheckpointInvocationID() string {
	if s.SpecialistToolCallID != "" {
		return s.SpecialistToolCallID
	}
	if s.SupervisorToolCallID != "" {
		return s.SupervisorToolCallID
	}
	return s.InvocationID
}

func (s AgentCodeExecutionScope) Validate() error {
	worker := s.RequestedBy == "specialist_runner"
	if worker && (s.Role != domain.AgentRoleSpecialist || !validAgentCodeIdentity(s.AgentID) || !validAgentCodeIdentity(s.AgentAttemptID) || !validAgentCodeIdentity(s.SpecialistToolCallID) || s.AgentID == s.RootAgentID || s.SupervisorToolCallID != "") {
		return errors.New("agent code worker requires its own recorded child attempt and call")
	}
	if !validAgentCodeIdentity(s.InvocationID) || s.OperationKey == "" ||
		!validAgentCodeIdentity(s.RunID) || !validAgentCodeIdentity(s.MissionID) ||
		!validAgentCodeIdentity(s.RootAgentID) || !validAgentCodeIdentity(s.SessionID) ||
		!validAgentCodeIdentity(s.WorkspaceID) || s.WorkspaceRoot == "" ||
		(s.SourceWorkspaceID != "" && !validAgentCodeIdentity(s.SourceWorkspaceID)) ||
		(s.SupervisorToolCallID != "" && !validAgentCodeIdentity(s.SupervisorToolCallID)) ||
		!validAgentCodeDigest(s.RootFingerprint, false) ||
		!validAgentCodeDigest(s.CapabilityGeneration, false) ||
		s.Surface != domain.ExecutionSurfaceCode || (!worker && s.Role != domain.AgentRoleRoot) ||
		!s.Phase.Valid() || !s.PermissionMode.Valid() || s.ModeRevision <= 0 ||
		s.PermissionRevision <= 0 || s.LeaseID == "" || s.LeaseGeneration <= 0 ||
		!validAgentCodeRuntimeBinding(s.PermissionMode, s.PermissionSnapshotID, s.PermissionGeneration, s.PermissionRuntimeEpoch, s.RunAuthorizationFence) ||
		(!worker && s.RequestedBy != "run_supervisor") {
		return errors.New("agent code tool requires an exact fenced Code/Root capability scope")
	}
	if _, err := domain.ParseProfile(string(s.Profile)); err != nil {
		return err
	}
	if err := s.PolicyDecision.Validate(); err != nil || !s.PolicyDecision.Allowed ||
		s.PolicyDecision.Approval != ApprovalAutomatic {
		return errors.New("agent code execution requires an automatic allowed gateway decision")
	}
	return nil
}

type AgentCodeExecutionResult struct {
	JSON     string
	Metadata map[string]string
	Replayed bool
}

type AgentCodeExecutor interface {
	ExecuteAgentCode(context.Context, AgentCodeExecutionScope, ToolName,
		json.RawMessage) (AgentCodeExecutionResult, error)
}

func (g *Gateway) WithAgentCodeExecutor(executor AgentCodeExecutor) *Gateway {
	if g != nil {
		g.agentCode = executor
	}
	return g
}

func (g *Gateway) invokeAgentCode(ctx context.Context, call ToolCall) (Outcome, error) {
	canonical, err := NormalizeAgentCodePayload(call.Name, call.Payload)
	if err != nil {
		return Outcome{}, err
	}
	call.Payload = canonical
	workspaceID, root, err := g.bindAgentCodeWorkspace(ctx, call)
	if err != nil {
		return Outcome{}, err
	}
	call.WorkspaceRoot = root
	rootFingerprint := call.RootFingerprint
	if !validAgentCodeDigest(rootFingerprint, false) {
		return Outcome{}, errors.New("agent code tool is missing its Go-issued root fingerprint")
	}
	policyDecision := g.checker.CheckToolCall(tools.Call{Name: string(call.Name),
		Args: map[string]string{"payload": string(canonical)}, WorkingDir: root})
	if !policyDecision.Allowed {
		return deniedOutcome(call, policyDecision)
	}
	if policyDecision.NeedsApproval {
		policyDecision.Allowed = false
		policyDecision.Reason = "agent code tool required unsupported gateway pre-approval: " +
			policyDecision.Reason
		return deniedOutcome(call, policyDecision)
	}
	decision, err := gatewayDecision(policyDecision, ApprovalAutomatic, "low")
	if err != nil {
		return Outcome{}, err
	}
	scope := AgentCodeExecutionScope{InvocationID: call.InvocationID, SupervisorToolCallID: call.SupervisorToolCallID,
		OperationKey: call.OperationKey, RunID: call.RunID, MissionID: call.MissionID,
		RootAgentID: call.AgentID, SessionID: call.SessionID, WorkspaceID: workspaceID,
		SourceWorkspaceID: call.WorkspaceID,
		WorkspaceRoot:     root, RootFingerprint: rootFingerprint,
		Surface: call.Surface, Phase: call.Phase, Role: call.Role, Profile: call.Profile,
		PermissionMode: call.PermissionMode, ModeRevision: call.ModeRevision,
		PermissionSnapshotID:   call.PermissionSnapshotID,
		PermissionGeneration:   call.PermissionGeneration,
		PermissionRuntimeEpoch: call.PermissionRuntimeEpoch,
		RunAuthorizationFence:  call.RunAuthorizationFence,
		PermissionRevision:     call.PermissionRevision,
		CapabilityGeneration:   call.CapabilityGeneration, LeaseID: call.LeaseID,
		LeaseGeneration: call.LeaseGeneration, RequestedBy: call.RequestedBy,
		PolicyDecision: decision}
	if call.RequestedBy == "specialist_runner" {
		scope.RootAgentID = call.RootAgentID
		scope.AgentID = call.AgentID
		scope.AgentAttemptID = call.AgentAttemptID
		scope.SpecialistToolCallID = call.SpecialistToolCallID
	}
	if err := scope.Validate(); err != nil {
		return Outcome{}, err
	}
	started := time.Now().UTC()
	var result AgentCodeExecutionResult
	if call.Name == RunCodeTool {
		result, err = g.executeRunCode(ctx, call, scope)
	} else {
		result, err = g.agentCode.ExecuteAgentCode(ctx, scope, call.Name, canonical)
	}
	completed := time.Now().UTC()
	if err != nil {
		return Outcome{}, err
	}
	stdout := redact.String(strings.ToValidUTF8(result.JSON, "?"))
	stdout, truncated := boundResultText(stdout, MaxResultStdoutBytes)
	metadata := make(map[string]string, len(result.Metadata)+4)
	for key, value := range result.Metadata {
		metadata[key] = redact.String(value)
	}
	metadata["registry"] = AgentCodeRegistryVersion
	metadata["capability_generation"] = call.CapabilityGeneration
	metadata["root_fingerprint"] = rootFingerprint
	metadata["replayed"] = fmt.Sprint(result.Replayed)
	artifactMetadata, captureErr := g.captureTerminalArtifacts(ctx, call, call.InvocationID,
		stdout, "", "application/json")
	for key, value := range artifactMetadata {
		metadata[key] = value
	}
	outcome := Outcome{Call: safeToolCall(call), Decision: decision,
		Execution: &Execution{Backend: "agent_code_workspace", Status: StatusCompleted,
			StartedAt: started, CompletedAt: &completed},
		Result: &Result{Status: StatusCompleted, Stdout: stdout, ExitCode: 0,
			MIME: "application/json", Truncated: truncated, Metadata: metadata,
			CompletedAt: completed}}
	return validateOutcome(outcome, captureErr)
}

func isAgentCodeTool(name ToolName) bool {
	if name == RunCodeTool {
		return true
	}
	_, found := AgentCodeToolDefinition(name)
	return found
}

func IsAgentCodeTool(name ToolName) bool { return isAgentCodeTool(name) }
