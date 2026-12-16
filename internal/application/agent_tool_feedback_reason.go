package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Only fixed host-authored batch rules are safe to return verbatim.
type supervisorBatchConstraint string

func (e supervisorBatchConstraint) Error() string { return string(e) }

// Only preparation may mark a model request as rejected before execution.
// index is zero-based, or -1 when the failure applies to the whole batch.
type supervisorToolCallRejection struct {
	index int
	err   error
}

func (e *supervisorToolCallRejection) Error() string { return e.err.Error() }
func (e *supervisorToolCallRejection) Unwrap() error { return e.err }

func rejectSupervisorToolCall(index int, err error) error {
	return &supervisorToolCallRejection{index: index, err: err}
}

type toolFeedbackCatalog struct {
	maxCalls   int
	childTools []toolgateway.ToolDefinition
}

func supervisorToolFeedbackReason(calls []llm.ToolCall, offered []llm.ToolSpec, rejection *llm.ToolRequestRejection, err error) string {
	if errors.Is(err, errAgentPermissionChanged) {
		return "No tools in this batch were executed. The operator changed permissions. Use the current tool list and propose the remaining work again."
	}
	index := -1
	var failed *supervisorToolCallRejection
	if errors.As(err, &failed) {
		index = failed.index
	} else if len(calls) == 1 {
		index = 0
	}
	catalog := toolFeedbackCatalog{maxCalls: domain.MaxSupervisorToolCallsPerRound}
	return catalog.reason(calls, offered, rejection, index, err)
}

func specialistToolFeedbackReason(calls []llm.ToolCall, offered []llm.ToolSpec, rejection *llm.ToolRequestRejection,
	failure *domain.SpecialistToolRejection,
) string {
	// This list includes Batch-only tools. Only an exact current offer can
	// identify a tool for feedback. No definition here grants availability.
	catalog := toolFeedbackCatalog{maxCalls: domain.MaxSpecialistToolCalls, childTools: toolgateway.SpecialistNativeToolDefinitions(true)}
	return catalog.reason(calls, offered, rejection, failure.Index, failure.Err)
}

func (c toolFeedbackCatalog) reason(calls []llm.ToolCall, offered []llm.ToolSpec, rejection *llm.ToolRequestRejection, index int, err error) string {
	// Error text and rejected call IDs, names, keys and values may all contain
	// private data. Only name a tool confirmed by the current host catalog.
	var reason string
	var constraint supervisorBatchConstraint
	switch {
	case len(calls) > c.maxCalls:
		reason = fmt.Sprintf("The batch exceeds the limit of %d calls. Split it across responses.", c.maxCalls)
	case index < 0 || index >= len(calls):
		reason = "The batch is invalid. Use unique call IDs, valid JSON arguments with unique keys, and separate dependent calls."
		if errors.As(err, &constraint) {
			reason = "To correct this batch, " + string(constraint) + "."
		}
	default:
		reason = c.rejectedCallHint(index, calls[index], offered, err)
	}
	if rejection != nil && rejection.VersionRepairFeedback() != "" && rejection.MatchesReceived(calls) &&
		c.knownVersionSources(calls, offered) {
		reason += " " + rejection.VersionRepairFeedback()
	}
	return sanitizeProtocolRepairReason("No tools in this batch were executed. " + reason)
}

// Version feedback can mention any member of the batch. An offered name
// still has to belong to a host registry before it can appear in a hint.
func (c toolFeedbackCatalog) knownVersionSources(calls []llm.ToolCall, offered []llm.ToolSpec) bool {
	for _, call := range calls {
		name := strings.TrimSpace(call.Name)
		if _, known := c.definition(toolgateway.ToolName(name), nil); !known {
			for _, spec := range offered {
				if strings.TrimSpace(spec.Name) == name {
					return false
				}
			}
		}
	}
	return true
}

// A worker can use shared tools or a narrower Batch workspace schema.
func (c toolFeedbackCatalog) definition(name toolgateway.ToolName, schema json.RawMessage) (toolgateway.ToolDefinition, bool) {
	def, known := toolgateway.SupervisorToolDefinition(name)
	for _, child := range c.childTools {
		if child.Name == name && (!known || bytes.Equal(child.InputSchema, schema)) {
			return child, true
		}
	}
	return def, known
}

func (c toolFeedbackCatalog) rejectedCallHint(index int, call llm.ToolCall, offered []llm.ToolSpec, err error) string {
	name := toolgateway.ToolName(strings.TrimSpace(call.Name))
	var spec llm.ToolSpec
	for i := range offered {
		if offered[i].Name == string(name) {
			if spec.Name != "" {
				return fmt.Sprintf("Call %d has an ambiguous tool definition. Choose another offered tool.", index+1)
			}
			spec = offered[i]
		}
	}
	def, known := c.definition(name, spec.Parameters)
	if !known || spec.Name == "" {
		return fmt.Sprintf("Call %d requested an unknown or unavailable tool. Choose only from the tools currently offered.", index+1)
	}
	var constraint supervisorBatchConstraint
	if errors.As(err, &constraint) {
		return fmt.Sprintf("Call %d (%s) was rejected because %s.", index+1, def.Name, constraint)
	}
	hint := toolgateway.ToolInputFeedback(err)
	if hint == "" {
		hint = toolArgumentHint(call.Arguments, spec, def)
	}
	switch name {
	case toolgateway.RunCodeTool:
		hint += " run_code is read-only. Send only a code string for workspace analysis."
		if supervisorOffersTool(offered, string(toolgateway.WorkspaceChangeTool)) {
			hint += fmt.Sprintf(" To create a new file, call workspace_change directly with version='%s', action='create', a workspace-relative path, expected_sha256='missing' and the full content. All encoded arguments together must fit in %d UTF-8 bytes.", toolgateway.AgentCodeRegistryVersion, toolgateway.MaxFileWritePayloadBytes)
		}
	case toolgateway.MCPToolCallTool:
		if supervisorOffersTool(offered, string(toolgateway.MCPToolSearchTool)) {
			hint += " Use mcp_tool_search to check the current invocation fields and argument schema."
		}
	}
	return fmt.Sprintf("Call %d (%s) was rejected. %s", index+1, def.Name, hint)
}

// Give field hints for static schemas only. Per-run schemas can differ from
// the registry. Their actual version guidance comes from ToolRequestRejection.
func toolArgumentHint(raw json.RawMessage, spec llm.ToolSpec, def toolgateway.ToolDefinition) string {
	var fields map[string]json.RawMessage
	if len(raw) > llm.MaxProviderToolPayloadSize || json.Unmarshal(raw, &fields) != nil || fields == nil {
		return "Send the arguments as one bounded JSON object."
	}
	// Managed browser actions and the external browser have different targeting
	// rules. Only return the fixed schema of the action actually offered.
	if def.Name == toolgateway.BrowserKeyTool || def.Name == toolgateway.BrowserClickTool {
		managed, ok := toolgateway.AgentBrowserToolDefinition(def.Name)
		if ok && bytes.Equal(spec.Parameters, managed.InputSchema) {
			var schema struct {
				Properties struct {
					Version struct{ Const string }
					Key     struct{ Enum []string }
				}
			}
			if json.Unmarshal(managed.InputSchema, &schema) == nil {
				version := schema.Properties.Version.Const
				if def.Name == toolgateway.BrowserKeyTool {
					return fmt.Sprintf("For the focused control send version=%q and one key from [%s]. Do not add a selector, snapshot_id or modifiers. Space requires a focused offline workspace preview button or non-editable body. Do not retry unsupported keys.", version, strings.Join(schema.Properties.Key.Enum, ", "))
				}
				return fmt.Sprintf("Use version=%q and the latest snapshot_id with either element_ref or the exact target:{name,role}. For a point click, use only point:{x,y,document_epoch,viewport:{width,height}} with the version. Never mix the two forms.", version)
			}
		}
	}
	// The default-shell branch is only advertised by the native host.
	// Never turn a rejected job operation into a suggestion to re-run it.
	if def.Name == toolgateway.CommandRuntimeTool {
		host := toolgateway.CommandRuntimeDefinitionForAdapter(commandruntimeadapter.Identity{Kind: commandruntimeadapter.KindHostUnsandboxed})
		if bytes.Equal(spec.Parameters, host.InputSchema) {
			if _, job := fields["job_id"]; job {
				return "For an existing job, use its original job_id and the offered version/action schema. Do not launch it again."
			}
			var action string
			rawAction, hasAction := fields["action"]
			if !hasAction || json.Unmarshal(rawAction, &action) == nil && (action == toolgateway.CommandRuntimeActionRun || action == toolgateway.CommandRuntimeActionStart) {
				return "For a new command use a command string with optional cwd (workspace-relative), timeout (milliseconds) and run_in_background (boolean). Do not mix this form with version, action or commands. Only request execution if needed. Approval rules still apply."
			}
		}
	}
	var schema struct {
		Required             []string `json:"required"`
		AdditionalProperties *bool    `json:"additionalProperties"`
		Properties           map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	if bytes.Equal(spec.Parameters, def.InputSchema) && json.Unmarshal(def.InputSchema, &schema) == nil {
		for _, key := range schema.Required {
			value, present := fields[key]
			if !present {
				return fmt.Sprintf("Missing required field %s.", key)
			}
			switch schema.Properties[key].Type {
			case "string":
				if value[0] != '"' {
					return fmt.Sprintf("The required field %s must be a string.", key)
				}
			case "integer":
				var number int64
				if bytes.Equal(value, []byte("null")) || json.Unmarshal(value, &number) != nil {
					return fmt.Sprintf("The required field %s must be an integer.", key)
				}
			case "boolean":
				if value[0] != 't' && value[0] != 'f' {
					return fmt.Sprintf("The required field %s must be a boolean.", key)
				}
			}
		}
		if schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
			for key := range fields {
				if _, ok := schema.Properties[key]; !ok {
					return "Remove fields outside the offered schema."
				}
			}
		}
	}
	return "Check the current argument schema and availability, or choose another offered tool."
}
