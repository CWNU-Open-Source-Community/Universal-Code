package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const RunExecutionPermissionControlPathTemplate = "/api/v1/runs/{run_id}/execution-permission"

type RunExecutionPermissionControlRequestView struct {
	Mode                    string `json:"mode"`
	Reason                  string `json:"reason,omitempty"`
	ConfirmFull             bool   `json:"confirm_full"`
	ConfirmWorkspaceAccess  bool   `json:"-"` // Retired wire fields; historical Go fixtures only.
	ConfirmUserApproval     bool   `json:"-"`
	ConfirmDangerFullAccess bool   `json:"-"`
	ConfirmDebugAccess      bool   `json:"-"`
}

type RunExecutionPermissionControlView struct {
	ExecutionPermission RunExecutionPermissionView `json:"execution_permission"`
	Replayed            bool                       `json:"replayed"`
}

func matchRunExecutionPermissionControlPath(requestPath string) (string, bool) {
	const prefix = "/api/v1/runs/"
	const suffix = "/execution-permission"
	if !strings.HasPrefix(requestPath, prefix) || !strings.HasSuffix(requestPath, suffix) {
		return "", false
	}
	runID := strings.TrimSuffix(strings.TrimPrefix(requestPath, prefix), suffix)
	if runID == "" || strings.Contains(runID, "/") {
		return "", false
	}
	return runID, true
}

func (a *API) serveRunExecutionPermissionControl(writer http.ResponseWriter,
	request *http.Request, requestID string, runID string,
) {
	if !a.authorizeRunOperation(writer, request, requestID, a.executionPermissionControlEnabled,
		"Run execution permission") {
		return
	}
	if err := validatePathIdentity(runID); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	if err := rejectQuery(request.URL.Query()); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	if err := validateJSONContentType(request.Header); err != nil {
		a.writeError(writer, requestID, err, http.StatusUnsupportedMediaType)
		return
	}
	operationKey, err := runExecutionProfileIdempotencyKey(request.Header)
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	body, err := readBoundedControlBody(request)
	if err != nil {
		status := 0
		if apperror.CodeOf(apperror.Normalize(err)) == apperror.CodeResourceExhausted {
			status = http.StatusRequestEntityTooLarge
		}
		a.writeError(writer, requestID, err, status)
		return
	}
	var view RunExecutionPermissionControlRequestView
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&view); err != nil {
		a.writeError(writer, requestID, apperror.Wrap(apperror.CodeInvalidArgument,
			"Run execution permission body must be one JSON object", err), 0)
		return
	}
	if err := ensureJSONEOF(decoder); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	service := application.NewRunExecutionPermissionService(
		a.store, a.executionPermissionCapabilities)
	result, err := service.Change(request.Context(),
		application.ChangeRunExecutionPermissionRequest{
			RunID: runID, Mode: view.Mode, OperationKey: operationKey,
			RequestedBy: "http_control", Reason: view.Reason,
			ConfirmFull:             view.ConfirmFull,
			ConfirmWorkspaceAccess:  view.ConfirmWorkspaceAccess,
			ConfirmUserApproval:     view.ConfirmUserApproval,
			ConfirmDangerFullAccess: view.ConfirmDangerFullAccess,
			ConfirmDebugAccess:      view.ConfirmDebugAccess,
		})
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	a.writeSuccessStatus(writer, requestID, RunExecutionPermissionControlView{
		ExecutionPermission: runExecutionPermissionView(
			result.Permission, a.executionPermissionCapabilities),
		Replayed: result.Replayed,
	}, nil, http.StatusAccepted)
}

func executionPermissionRuntimeView(
	capabilities domain.ExecutionPermissionRuntimeCapabilities,
) ExecutionPermissionRuntimeView {
	return ExecutionPermissionRuntimeView{
		WorkspaceSandboxEnabled: capabilities.WorkspaceSandboxEnabled,
		OperatorApprovalEnabled: capabilities.OperatorApprovalEnabled,
		DangerFullAccessEnabled: capabilities.DangerFullAccessEnabled,
	}
}
