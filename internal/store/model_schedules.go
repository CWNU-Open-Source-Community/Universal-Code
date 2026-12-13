package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/scheduler"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

const modelScheduleCreator = "chat_schedule"
const modelScheduleOperationSchema = `CREATE TABLE chat_schedule_operations (
	operation_key_digest TEXT PRIMARY KEY, invocation_id TEXT NOT NULL UNIQUE REFERENCES run_tool_calls(id) ON DELETE CASCADE,
	request_fingerprint TEXT NOT NULL, result_json TEXT NOT NULL CHECK(json_valid(result_json))
)`

func (s *SQLiteStore) ExecuteScheduleTask(ctx context.Context, call toolgateway.ToolCall) (json.RawMessage, error) {
	if call.Name != toolgateway.ScheduleTaskTool {
		return nil, apperror.New(apperror.CodeInvalidArgument, "schedule_task call required")
	}
	payload, err := toolgateway.NormalizeScheduleTask(call.Name, call.Payload)
	if err != nil {
		return nil, err
	}
	var p toolgateway.ScheduleTaskInput
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	missionID, err := requireChargedMemorySessionTx(ctx, tx, call)
	if err != nil {
		return nil, err
	}
	if err := requireRootMemoryCallTx(ctx, tx, call); err != nil {
		return nil, err
	}
	var threadID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM threads WHERE active_run_id=? AND mission_id=? AND workspace_id=? AND status='active'`, call.RunID, missionID, call.WorkspaceID).Scan(&threadID); err != nil {
		return nil, err
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, call.RunID)
	if err != nil {
		return nil, err
	}
	if mode.Surface != domain.ExecutionSurfaceCode {
		return nil, apperror.New(apperror.CodePolicyDenied, "scheduled tasks require an active Code chat")
	}
	if p.Action == "list" {
		const page = 10
		rows, err := tx.QueryContext(ctx, scheduledJobSelect+` WHERE execution_mode='automatic'
			AND json_extract(spec_json,'$.execution_target.thread_id')=? ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?`, threadID, page+1, p.Offset)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		jobs := make([]domain.ScheduledJob, 0, page)
		var next *int
		for rows.Next() {
			if len(jobs) == page {
				offset := p.Offset + page
				next = &offset
				break
			}
			entry, err := scanScheduledJob(rows)
			if err != nil {
				return nil, err
			}
			if prompt := []rune(entry.Job.Spec.ExecutionTarget.Prompt); len(prompt) > 160 {
				entry.Job.Spec.ExecutionTarget.Prompt = string(prompt[:160]) + "…"
			}
			jobs = append(jobs, entry.Job)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return json.Marshal(struct {
			Jobs []domain.ScheduledJob `json:"jobs"`
			Next *int                  `json:"next_offset,omitempty"`
		}{jobs, next})
	}
	key := runmutation.OperationKeyDigest(string(call.Name), call.RunID, call.OperationKey)
	fp := runmutation.Fingerprint("chat_schedule.v1", threadID, call.WorkspaceID, call.AgentID, string(payload))
	var oldFP, receipt string
	err = tx.QueryRowContext(ctx, `SELECT request_fingerprint,result_json FROM chat_schedule_operations WHERE operation_key_digest=?`, key).Scan(&oldFP, &receipt)
	if err == nil {
		if oldFP != fp {
			return nil, apperror.New(apperror.CodeConflict, "schedule operation has changed")
		}
		return json.RawMessage(receipt), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var record scheduledJobRecord
	if p.ID != "" {
		record, err = scanScheduledJob(tx.QueryRowContext(ctx, scheduledJobSelect+` WHERE id=? AND execution_mode='automatic' AND json_extract(spec_json,'$.execution_target.thread_id')=?`, p.ID, threadID))
		if err != nil {
			return nil, err
		}
		if p.Action == "get" {
			return json.Marshal(record.Job)
		}
		if record.Job.Revision != p.Revision || record.Job.Status.Terminal() {
			return nil, apperror.New(apperror.CodeConflict, "scheduled task is terminal or its revision has changed")
		}
	}
	now := time.Now().UTC()
	transition := func(action domain.ScheduledJobAction) (domain.ScheduledJob, error) {
		operation := domain.ScheduledJobOperation{ProtocolVersion: domain.ScheduledJobControlProtocolVersion,
			KeyDigest: key, RequestFingerprint: fp, JobID: record.Job.ID, RunID: record.Job.OwnerRunID, Action: action,
			ExpectedRevision: p.Revision, RequestedBy: modelScheduleCreator, CreatedAt: now}
		return transitionScheduledJobTx(ctx, tx, record, operation)
	}
	var job domain.ScheduledJob
	if p.Action == "create" || p.Action == "update" {
		spec, err := chatScheduleSpec(call.RunID, threadID, p, record.Job, now)
		if err != nil {
			return nil, err
		}
		if p.Action == "update" {
			if _, err := transition(domain.ScheduledJobCancel); err != nil {
				return nil, err
			}
		}
		job = domain.ScheduledJob{ID: idgen.New("scheduled-job"), Spec: spec, OwnerRunID: call.RunID, OwnerRootAgentID: call.AgentID,
			Status: domain.ScheduledJobPaused, Revision: 1, CreatedBy: modelScheduleCreator, CreatedAt: now, UpdatedAt: now}
		if err := job.Validate(); err != nil {
			return nil, err
		}
		if err := insertScheduledJobTx(ctx, tx, job); err != nil {
			return nil, err
		}
		run, _, err := getCoordinatorRunTx(ctx, tx, call.RunID)
		if err != nil {
			return nil, err
		}
		if err := appendScheduledJobEventTx(ctx, tx, run, events.ScheduledJobCreatedEvent, "scheduled_job_control", job.ID,
			map[string]any{"execution_mode": spec.ExecutionMode, "confirmation_required": true, "replaces": p.ID}, now); err != nil {
			return nil, err
		}
	} else {
		job, err = transition(domain.ScheduledJobAction(p.Action))
		if err != nil {
			return nil, err
		}
	}
	result, err := json.Marshal(struct {
		Job               domain.ScheduledJob `json:"job"`
		NeedsConfirmation bool                `json:"confirmation_required"`
	}{
		job, job.Status == domain.ScheduledJobPaused && job.ExecutionConsentVersion == 0})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chat_schedule_operations(operation_key_digest,invocation_id,request_fingerprint,result_json) VALUES(?,?,?,?)`,
		key, call.InvocationID, fp, string(result)); err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func chatScheduleSpec(runID, threadID string, p toolgateway.ScheduleTaskInput, previous domain.ScheduledJob, now time.Time) (domain.ScheduledJobSpec, error) {
	schedule := domain.ScheduledJobSchedule{Kind: domain.ScheduledJobOnce, Timezone: "UTC", MisfirePolicy: domain.ScheduledJobMisfireRunOnce}
	prompt, maxRuns := p.Prompt, 1
	if previous.ID != "" {
		schedule = previous.Spec.Schedule
		if prompt == "" {
			prompt = previous.Spec.ExecutionTarget.Prompt
		}
		maxRuns = previous.Spec.MaxRounds - previous.RoundsCompleted
	}
	if p.Timezone != "" {
		schedule.Timezone = p.Timezone
	}
	if p.Interval != nil {
		schedule.IntervalSeconds = *p.Interval
		if *p.Interval == 0 {
			schedule.Kind = domain.ScheduledJobOnce
			maxRuns = 1
		} else {
			if schedule.Kind == domain.ScheduledJobOnce {
				maxRuns = 30
			}
			schedule.Kind = domain.ScheduledJobPeriodic
		}
	}
	if p.MaxRuns != nil {
		maxRuns = *p.MaxRuns
	}
	if schedule.Kind == domain.ScheduledJobOnce && maxRuns != 1 {
		return domain.ScheduledJobSpec{}, errors.New("one-time tasks must have exactly one run")
	}
	if p.At != nil {
		schedule.AnchorAt = *p.At
	} else if !schedule.AnchorAt.After(now) {
		next, err := scheduler.NextOccurrence(schedule, now)
		if err != nil {
			return domain.ScheduledJobSpec{}, err
		}
		schedule.AnchorAt = next
	}
	if !schedule.AnchorAt.After(now) {
		return domain.ScheduledJobSpec{}, errors.New("schedule a future start time")
	}
	deadline := time.Unix(schedule.AnchorAt.Unix()+int64(maxRuns-1)*schedule.IntervalSeconds+86400, 0).UTC()
	if deadline.Year() > 9999 {
		return domain.ScheduledJobSpec{}, errors.New("schedule deadline exceeds the supported range")
	}
	spec := domain.ScheduledJobSpec{Version: domain.ScheduledJobProtocolVersion, TargetRunID: runID, Schedule: schedule,
		DeadlineAt: deadline, MaxRounds: maxRuns, MaxElapsedSeconds: domain.MaxScheduledJobElapsedSeconds,
		Retry:        domain.ScheduledJobRetryPolicy{MaxAttempts: 1, InitialBackoffSeconds: 1, MaxBackoffSeconds: 1},
		Notification: domain.ScheduledJobNotifyAll, ExecutionMode: domain.ScheduledJobAutomatic,
		ExecutionTarget: &domain.ScheduledJobExecutionTarget{Kind: "thread", ThreadID: threadID, Prompt: prompt}}
	return spec, spec.Validate()
}
