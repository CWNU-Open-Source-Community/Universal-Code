package application

import (
	"context"
	"encoding/json"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type workItemToolStore interface {
	WorkItemStore
	GetRunExecutionPermission(context.Context, string) (domain.RunExecutionPermissionSnapshot, error)
	ValidateWorkItemToolCall(context.Context, toolgateway.ToolCall) error
	ApplyWorkItemToolTransition(context.Context, toolgateway.ToolCall, string,
		func(domain.WorkItem, string) (domain.WorkItem, events.Event, error)) (toolgateway.WorkItemTransitionResult, error)
}

type workItemTools struct {
	store workItemToolStore
	caps  domain.ExecutionPermissionRuntimeCapabilities
}

func (e workItemTools) ExecuteWorkItemTool(ctx context.Context, call toolgateway.ToolCall) (json.RawMessage, error) {
	payload, err := toolgateway.NormalizeSupervisorToolPayload(call.Name, call.Payload)
	if err != nil {
		return nil, apperror.Wrap(apperror.CodeInvalidArgument, "invalid work item tool request", err)
	}
	if err := e.checkWorkerPermission(ctx, call); err != nil {
		return nil, err
	}
	switch call.Name {
	case toolgateway.WorkItemListTool:
		if err := e.store.ValidateWorkItemToolCall(ctx, call); err != nil {
			return nil, err
		}
		var p toolgateway.WorkItemListInput
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, err
		}
		filter := domain.WorkItemFilter{RunID: call.RunID, OwnerAgentID: call.AgentID, Offset: p.Offset, Limit: p.Limit + 1}
		if p.Status != "" {
			filter.Statuses = []domain.WorkItemStatus{p.Status}
		}
		items, err := NewWorkItemService(e.store).List(ctx, filter)
		if err != nil {
			return nil, err
		}
		type summary struct {
			ID            string                  `json:"work_item_id"`
			Title         string                  `json:"title"`
			Status        domain.WorkItemStatus   `json:"status"`
			Priority      domain.WorkItemPriority `json:"priority"`
			Version       int64                   `json:"version"`
			BlockedReason string                  `json:"blocked_reason,omitempty"`
		}
		page := struct {
			Items      []summary `json:"items"`
			NextOffset int       `json:"next_offset,omitempty"`
		}{Items: []summary{}}
		if len(items) > p.Limit {
			items = items[:p.Limit]
			page.NextOffset = p.Offset + p.Limit
		}
		for _, item := range items {
			page.Items = append(page.Items, summary{item.ID, redact.String(item.Title), item.Status,
				item.Priority, item.Version, truncateWorkBoardText(redact.String(item.BlockedReason), 320)})
		}
		if err := e.store.ValidateWorkItemToolCall(ctx, call); err != nil {
			return nil, err
		}
		if err := e.checkWorkerPermission(ctx, call); err != nil {
			return nil, err
		}
		return json.Marshal(page)
	case toolgateway.WorkItemTransitionTool:
		var p toolgateway.WorkItemTransitionInput
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, err
		}
		receipt, err := e.store.ApplyWorkItemToolTransition(ctx, call, p.WorkItemID, func(current domain.WorkItem, missionID string) (domain.WorkItem, events.Event, error) {
			return prepareWorkItemTransition(current, missionID, p.ExpectedVersion, p.Status, p.Reason)
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(receipt)
	default:
		return nil, apperror.New(apperror.CodeInvalidArgument, "unsupported work item tool")
	}
}

func (e workItemTools) checkWorkerPermission(ctx context.Context, call toolgateway.ToolCall) error {
	if call.RequestedBy != "specialist_runner" {
		return nil
	}
	permission, err := e.store.GetRunExecutionPermission(ctx, call.RunID)
	if err != nil {
		return err
	}
	if permission.Mode != call.PermissionMode || permission.Revision != call.PermissionRevision ||
		!agentCodeRuntimeCurrent(e.caps, permission, call.PermissionSnapshotID, call.PermissionGeneration,
			call.PermissionRuntimeEpoch, call.RunAuthorizationFence) {
		return apperror.New(apperror.CodePolicyDenied, "worker work item permission changed")
	}
	return nil
}
