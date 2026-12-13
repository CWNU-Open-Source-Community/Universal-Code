package application

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/officetools"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func officeSkillInContext(items []skills.ContextItem) bool {
	return slices.ContainsFunc(items, func(item skills.ContextItem) bool { return item.Name == "office" })
}

type officeDocumentStore interface {
	builtinSkillReadStore
	ListSupervisorFileAttachmentInputs(context.Context, domain.SupervisorCheckpoint) (domain.FileAttachmentInputSet, error)
	GetWorkspaceFileAttachment(context.Context, string, string) (domain.WorkspaceFileAttachment, []byte, error)
	GetThreadDeliveredOfficeFile(context.Context, string, string) (domain.FileAttachmentInput, error)
	SaveWorkspaceFileAttachment(context.Context, string, string, string, string, []byte) (domain.WorkspaceFileAttachment, error)
	InspectWorkspaceFileAttachmentRequest(context.Context, string, string) (domain.FileAttachmentObservation, error)
	SaveWorkspaceImage(context.Context, string, string, string, string, []byte) (domain.WorkspaceImage, error)
	GetWorkspaceImageByOperationKey(context.Context, string, string) (domain.WorkspaceImage, bool, error)
}

func officeSaveKey(runID, callID string) string {
	return runmutation.Fingerprint("office_document.v1", runID, callID)
}

func requireOfficeSkill(ctx context.Context, st builtinSkillReadStore, runID string, mode domain.RunModeSnapshot) error {
	registry, err := skills.BuiltinRegistry()
	if err != nil {
		return err
	}
	selection, _, err := st.GetSkillSelectionByRun(ctx, runID)
	if err != nil {
		return err
	}
	if pin := operatorSkillPin(selection, "office"); pin != nil {
		if _, err := registry.ReadForModel(pin.Name, pin.Version, pin.ContentSHA256, skillExecution(mode)); err == nil {
			return nil
		}
	}
	items, _, err := (&builtinSkillReader{st, registry}).contextItems(ctx, runID, mode, nil)
	if err != nil {
		return err
	}
	if !officeSkillInContext(items) {
		return apperror.New(apperror.CodeFailedPrecondition, "read the built-in office skill before using office_document")
	}
	return nil
}

func (e *AgentCodeToolExecutor) officeDocument(ctx context.Context, scope toolgateway.AgentCodeExecutionScope, payload json.RawMessage, policy workspace.AgentCodePathPolicy) (domain.OfficeDocumentResult, error) {
	output := domain.OfficeDocumentResult{Version: "office_document_result.v1", FileWorkspaceID: scope.WorkspaceID, RootFingerprint: scope.RootFingerprint}
	st, ok := e.store.(officeDocumentStore)
	if !ok || scope.RequestedBy != "run_supervisor" || scope.SupervisorToolCallID == "" {
		return output, apperror.New(apperror.CodeFailedPrecondition, "Office requires a root chat and file attachment storage")
	}
	mode, err := st.GetRunMode(ctx, scope.RunID)
	if err != nil {
		return output, err
	}
	if err := requireOfficeSkill(ctx, st, scope.RunID, mode); err != nil {
		return output, err
	}
	var input toolgateway.OfficeDocumentPayload
	if err := json.Unmarshal(payload, &input); err != nil {
		return output, err
	}
	output.Source = input.Source()
	key := officeSaveKey(scope.RunID, scope.SupervisorToolCallID)
	workspaceID := scope.ControlWorkspaceID()
	// Resume an interrupted call from the already saved bytes. Office ZIP or
	// PDF metadata can differ between two conversions of the same document.
	if input.Action == "render" {
		image, found, err := st.GetWorkspaceImageByOperationKey(ctx, workspaceID, key)
		if err != nil || found {
			output.Image = &image
			return output, err
		}
	} else {
		observation, err := st.InspectWorkspaceFileAttachmentRequest(ctx, workspaceID, key)
		if err != nil || observation.Attachment != nil {
			output.File = observation.Attachment
			return output, err
		}
	}
	runtime, err := officetools.OpenDefault()
	if err != nil {
		return output, apperror.Wrap(apperror.CodeFailedPrecondition, "install the Office runtime with universal-code office install", err)
	}
	name := path.Base(input.Path)
	var data []byte
	if input.AttachmentID != "" {
		name, data, err = officeAttachmentInput(ctx, st, scope, input.AttachmentID)
	} else {
		data, err = workspace.AgentCodeReadBinary(scope.WorkspaceRoot, input.Path, 32<<20, policy)
	}
	if err != nil {
		return output, err
	}
	result, err := runtime.Execute(ctx, officetools.Request{Action: input.Action, Name: name, Format: input.Format,
		Page: input.Page, Sheet: input.Sheet, Range: input.Range}, data)
	if err != nil {
		if ctx.Err() != nil {
			return output, ctx.Err()
		}
		return output, apperror.Wrap(apperror.CodeInvalidArgument, "Office could not process this document", err)
	}
	if err := e.validateScope(ctx, scope, toolgateway.OfficeDocumentTool); err != nil {
		return output, err
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	if input.Action == "render" {
		image, err := st.SaveWorkspaceImage(ctx, workspaceID, key, result.MIME, fmt.Sprintf("%s-p%d.png", stem, input.Page), result.Data)
		output.Image = &image
		return output, err
	}
	file, err := st.SaveWorkspaceFileAttachment(ctx, workspaceID, key, result.MIME, stem+"."+result.Extension, result.Data)
	output.File = &file
	return output, err
}

func officeAttachmentInput(ctx context.Context, st officeDocumentStore, scope toolgateway.AgentCodeExecutionScope, id string) (string, []byte, error) {
	cp, found, err := st.GetSupervisorCheckpoint(ctx, scope.RunID)
	if err != nil {
		return "", nil, err
	}
	if !found || cp.LeaseID != scope.LeaseID || cp.LeaseGeneration != scope.LeaseGeneration {
		return "", nil, apperror.New(apperror.CodeConflict, "Office attachment input belongs to another execution")
	}
	set, err := st.ListSupervisorFileAttachmentInputs(ctx, cp)
	if err != nil {
		return "", nil, err
	}
	var source domain.FileAttachmentInput
	if i := slices.IndexFunc(set.Files, func(f domain.FileAttachmentInput) bool { return f.ID == id }); i >= 0 {
		source = set.Files[i]
	} else {
		source, err = st.GetThreadDeliveredOfficeFile(ctx, scope.RunID, id)
		if err != nil {
			return "", nil, err
		}
	}
	file, data, err := st.GetWorkspaceFileAttachment(ctx, source.WorkspaceID, id)
	if err != nil {
		return "", nil, err
	}
	if domain.NewFileAttachmentInput(file) != source {
		return "", nil, apperror.New(apperror.CodeConflict, "Office attachment no longer matches its chat receipt")
	}
	return file.Name, data, nil
}
