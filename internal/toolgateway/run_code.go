package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	quickjs "github.com/go-quickjs/go-quickjs"
)

const (
	RunCodeTool           ToolName = "run_code"
	maxProgramSourceBytes          = 16 << 10
	maxProgramResultBytes          = 24 << 10
	maxProgramReads                = 16
	programTimeout                 = 15 * time.Second
)

var programReadTools = [...]ToolName{WorkspaceListTool, WorkspaceGlobTool, WorkspaceGrepTool, WorkspaceReadTool}

var runCodeDefinition = func() ToolDefinition {
	outputs := [...]string{"{items:[{path,kind,size_bytes}],next_cursor?}", "{paths:[string],next_cursor?}", "{matches:[{path,line,snippet}],next_cursor?}", "{path,content,start_line,end_line,total_lines,total_bytes,content_sha256}"}
	var sdk strings.Builder
	for i, name := range programReadTools {
		definition, ok := AgentCodeToolDefinition(name)
		var native struct {
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if !ok || json.Unmarshal(definition.InputSchema, &native) != nil || len(native.Required) == 0 {
			panic("invalid native workspace SDK schema: " + string(name))
		}
		var optional []string
		for field := range native.Properties {
			if !slices.Contains(native.Required, field) {
				optional = append(optional, field+"?")
			}
		}
		slices.Sort(optional)
		fields := append(native.Required, optional...)
		fmt.Fprintf(&sdk, "\nawait tools.%s({%s}) -> %s", name, strings.Join(fields, ", "), outputs[i])
	}
	return ToolDefinition{Name: RunCodeTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
		Description: "Run read-only JavaScript to inspect the workspace. It cannot create or edit files. Each call starts fresh. Variables and generated content do not persist. Use workspace_change directly to write a deliverable. Send only code (up to 16384 UTF-8 bytes). Branch on parsed results and return a compact JSON value. Available SDK methods (? marks optional fields)" + sdk.String() +
			"\nSet version='agent-code-tools.v1' on each SDK read. Paths are workspace-relative, pattern is a slash-separated file glob, limit is 1..200, line numbers are 1-based and inclusive. grep takes a literal query by default, case_sensitive and regex are booleans. Each read has the native tool's permission checks and budget charge. Up to 16 reads, 15 seconds, 24 KiB returned. No system, network or module APIs.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["code"],"properties":{"code":{"type":"string","minLength":1,"maxLength":16384,"x-maxBytes":16384,"description":"Async JavaScript function body, at most 16384 UTF-8 bytes. Use the read-only SDK and return a JSON value."}}}`)}
}()

// The program derives its permissions from the same turn's native read tools.
// Keeping it outside the native registry preserves existing authority digests
// and the independently narrowed worker catalogue.
func (s AgentCodeCapabilitySnapshot) AllowsWorkspaceTool(name ToolName) bool {
	if name == RunCodeTool {
		if s.Surface != string(domain.ExecutionSurfaceCode) || s.Role != string(domain.AgentRoleRoot) {
			return false
		}
		for _, dependency := range programReadTools {
			if !s.AllowsWorkspaceTool(dependency) {
				return false
			}
		}
		return true
	}
	for _, item := range s.Tools {
		if item.Name == name {
			return item.Available
		}
	}
	return false
}

type runCodePayload struct {
	Code string `json:"code"`
}

func decodeRunCode(payload json.RawMessage) (runCodePayload, error) {
	var input runCodePayload
	if err := decodeStrictAgentCodePayload(payload, &input); err != nil {
		return input, err
	}
	if strings.TrimSpace(input.Code) == "" {
		return input, inputFeedback("The required code field must contain a nonempty JavaScript function body.")
	}
	if len(input.Code) > maxProgramSourceBytes {
		return input, inputFeedback(fmt.Sprintf("The code field exceeds the limit of %d UTF-8 bytes. Shorten the program or split the reads across calls.", maxProgramSourceBytes))
	}
	return input, nil
}

type runCodeScopeChecker interface {
	CheckRunCodeScope(context.Context, AgentCodeExecutionScope) error
}

type programReadRecord struct {
	Tool         ToolName `json:"tool"`
	InvocationID string   `json:"invocation_id,omitempty"`
	Status       string   `json:"status"`
}

func (g *Gateway) executeRunCode(ctx context.Context, call ToolCall, scope AgentCodeExecutionScope) (AgentCodeExecutionResult, error) {
	var result AgentCodeExecutionResult
	if scope.RequestedBy != "run_supervisor" || scope.Role != domain.AgentRoleRoot || call.SupervisorToolCallID == "" || call.AgentAttemptID == "" {
		return result, apperror.New(apperror.CodePolicyDenied, "run_code requires the current root Code turn")
	}
	checker, ok := g.agentCode.(runCodeScopeChecker)
	if !ok || g.budgetStore == nil {
		return result, apperror.New(apperror.CodeFailedPrecondition, "workspace program authority or tool budget is unavailable")
	}
	if err := checker.CheckRunCodeScope(ctx, scope); err != nil {
		return result, err
	}
	input, err := decodeRunCode(call.Payload)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, programTimeout)
	defer cancel()
	records := make([]programReadRecord, 0)
	var budgetErr error
	raw, err := runWorkspaceProgram(ctx, input.Code, func(name ToolName, payload json.RawMessage) (json.RawMessage, error) {
		if budgetErr != nil {
			return nil, budgetErr
		}
		if len(records) >= maxProgramReads {
			budgetErr = apperror.New(apperror.CodeResourceExhausted, "run_code reached its limit of 16 workspace reads")
			return nil, budgetErr
		}
		read := call
		read.Name, read.Payload, read.InvocationID = name, payload, ""
		read.OperationKey = runmutation.Fingerprint("run_code.read.v1", call.SupervisorToolCallID, strconv.Itoa(len(records)+1))
		receipt, readErr := g.Invoke(ctx, read)
		record := programReadRecord{Tool: name, InvocationID: receipt.Call.InvocationID, Status: "failed"}
		switch {
		case readErr != nil:
			if apperror.CodeOf(readErr) == apperror.CodeResourceExhausted {
				budgetErr = readErr
			}
		case !receipt.Decision.Allowed:
			record.Status = "denied"
			readErr = apperror.New(apperror.CodePolicyDenied, receipt.Decision.Reason)
		case receipt.Result == nil || receipt.Result.Status != StatusCompleted || receipt.Result.Truncated || !json.Valid([]byte(receipt.Result.Stdout)):
			readErr = errors.New("workspace tool did not return a complete JSON page; request a smaller page")
		default:
			record.Status = "completed"
		}
		records = append(records, record)
		if readErr != nil {
			return nil, readErr
		}
		return json.RawMessage(receipt.Result.Stdout), nil
	})
	if budgetErr != nil {
		return result, budgetErr
	}
	if err != nil {
		return result, err
	}
	if err := checker.CheckRunCodeScope(ctx, scope); err != nil {
		return result, err
	}
	body, err := json.Marshal(struct {
		Result json.RawMessage `json:"result"`
		Calls  int             `json:"tool_calls"`
	}{raw, len(records)})
	if err != nil {
		return result, err
	}
	if len(body) > maxProgramResultBytes {
		return result, apperror.New(apperror.CodeResourceExhausted, "run_code result exceeds 24 KiB; return a smaller summary")
	}
	trace, err := json.Marshal(records)
	if err != nil {
		return result, err
	}
	return AgentCodeExecutionResult{JSON: string(body), Metadata: map[string]string{"program_reads": string(trace)}}, nil
}

// Only primitive JSON crosses the VM boundary. The Go callback is private to
// the SDK closure. Each evaluation owns a fresh runtime with no module loader
// or OS bindings. Deadlines also cover queued promise jobs and serialization.
func runWorkspaceProgram(ctx context.Context, code string, read func(ToolName, json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error) {
	rt := quickjs.New(quickjs.WithMemoryLimit(24<<20), quickjs.WithStackSize(8192), quickjs.WithMaxCallDepth(128),
		quickjs.WithLocale("en-US"), quickjs.WithoutCodeGeneration())
	defer rt.Close()
	factory, err := rt.EvalContext(ctx, `((read, names) => {
		const {parse, stringify} = JSON;
		const tools = Object.create(null);
		for (const name of names) tools[name] = async (args) => parse(read(name, stringify(args)));
		return Object.freeze(tools);
	})`)
	if err != nil {
		return nil, err
	}
	readJSON := func(name string, payload string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		tool := ToolName(name)
		if !slices.Contains(programReadTools[:], tool) {
			return "", errors.New("tool unavailable in the workspace program")
		}
		if len(payload) > MaxAgentCodePayloadBytes {
			return "", errors.New("workspace read arguments exceed the native tool limit")
		}
		value, err := read(tool, json.RawMessage(payload))
		return string(value), err
	}
	sdk, err := factory.CallContext(ctx, readJSON, programReadTools[:])
	if err != nil {
		return nil, err
	}
	stringify, err := rt.EvalContext(ctx, "JSON.stringify")
	if err != nil {
		return nil, err
	}
	program, err := rt.EvalContext(ctx, "(async function(tools) {\n\"use strict\";\n"+code+"\n})")
	if err != nil {
		return nil, workspaceProgramError(ctx, err)
	}
	pending, err := program.CallContext(ctx, sdk)
	if err != nil {
		return nil, workspaceProgramError(ctx, err)
	}
	resolved, err := pending.Await(ctx)
	if err != nil {
		return nil, workspaceProgramError(ctx, err)
	}
	result, err := stringify.CallContext(ctx, resolved)
	if err != nil {
		return nil, workspaceProgramError(ctx, err)
	}
	if !result.IsString() {
		return nil, apperror.New(apperror.CodeInvalidArgument, "run_code must return a JSON value")
	}
	raw := result.String()
	if len(raw) > maxProgramResultBytes {
		return nil, apperror.New(apperror.CodeResourceExhausted, "run_code result exceeds 24 KiB; return a smaller summary")
	}
	if !json.Valid([]byte(raw)) {
		return nil, apperror.New(apperror.CodeInvalidArgument, "run_code must return a JSON value")
	}
	return json.RawMessage(raw), nil
}

func workspaceProgramError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return apperror.Normalize(ctx.Err())
	}
	// A rejected async function carries the VM's allocation error as a JS
	// exception, after the original Go sentinel has crossed the Promise.
	var rejection *quickjs.Error
	if errors.Is(err, quickjs.ErrMemoryLimit) || errors.As(err, &rejection) && rejection.Error() == quickjs.ErrMemoryLimit.Error() {
		return apperror.New(apperror.CodeResourceExhausted, "run_code exceeded its JavaScript heap limit")
	}
	if code := apperror.CodeOf(err); code != apperror.CodeInternal {
		return err
	}
	message, _ := boundResultText(err.Error(), 1024)
	return apperror.New(apperror.CodeInvalidArgument, "run_code: "+message)
}
