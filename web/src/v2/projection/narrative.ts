import type { LocaleText } from "../../lib/locale";
import type { PublicModelStreamSnapshot, ThreadTranscriptItemView } from "../../api/types";
import { compareTimestamps } from "../../lib/compare-timestamps";
import { confirmsAtOrAfter, isConfirmationTimestamp, isSavedRootMessage } from "../../lib/transcript-confirmation";
import { localUIMessage } from "../../lib/local-ui-message";
import type { PublicModelStreamStatus } from "../../hooks/use-public-model-stream";
import { validImageAttachments, type WorkspaceImageAttachment } from "../../api/image-attachments";
import { validFileAttachments, type WorkspaceFileAttachment } from "../../api/file-attachments";
import { narrativeTaskIndex, narrativeTaskFields, narrativeTaskSource, type NarrativeTask, type NarrativeTaskSource } from "./narrative-task";
import type { ThreadPeerMessage } from "../../api/thread-peer-messages";

export type NarrativeToolKind = "search" | "read" | "edit" | "execute" | "verify" | "plan";
export type NarrativeFileChange = "proposed" | "approved" | "applied" | "denied" | "failed" | "unknown";

const questionProgressStatuses = new Set(["pending", "in_progress", "ready_for_validation", "running", "completed"]);

function localizedFileChangeLabels(t: LocaleText): Record<NarrativeFileChange, string> { return {
  proposed: t("已提出修改，等待审阅", "Changes proposed; awaiting review"),
  approved: t("修改已批准，尚未应用", "Changes approved; not yet applied"),
  applied: t("修改已应用", "Changes applied"),
  denied: t("修改已拒绝", "Changes rejected"),
  failed: t("文件修改失败", "File change failed"),
  unknown: t("文件修改记录", "File change record"),
}; }

export const fileChangeLabels = localizedFileChangeLabels((chinese) => chinese);

export type ThreadTranscriptActivityItem = ThreadTranscriptItemView & {
  activity_detail_ref?: string;
  detail_available?: boolean;
  attachments?: WorkspaceFileAttachment[];
  task?: NarrativeTaskSource;
};

export type NarrativeEntry = (
  | {
      id: string;
      kind: "files";
      files: string[];
      images?: WorkspaceImageAttachment[];
      attachments?: WorkspaceFileAttachment[];
      runId: string;
      createdAt: string;
    }
  | {
      id: string;
      kind: "peer";
      message: ThreadPeerMessage;
      text: string;
      createdAt: string;
      provisional: false;
    }
  | {
      id: string;
      kind: "user";
      branchSourceID?: string;
      text: string;
      images?: WorkspaceImageAttachment[];
      attachments?: WorkspaceFileAttachment[];
      status?: string;
      deliveryMode?: string;
      promotedToMessageID?: string;
      promotedFromMessageID?: string;
      createdAt: string;
      provisional: boolean;
    }
  | {
      id: string;
      kind: "assistant";
      messageIDs?: string[];
      // Text contributors exclude repeated endings; messageIDs still retains
      // every source identity for navigation and branching. Export uses these
      // contributors to recover the original saved text without display trims.
      textMessageIDs?: string[];
      text: string;
      runId?: string;
      branchSourceID?: string;
      changeSourceID?: string;
      // Which provider/model produced this reply, joined from the attempt's
      // model-call record. Mid-thread model switching (#470) makes the
      // attribution otherwise ambiguous.
      model?: string;
      createdAt: string;
      provisional: boolean;
    }
  | {
      id: string;
      kind: "activity";
      activity: NarrativeToolKind;
      title: string;
      detail: string;
      status: string;
      createdAt: string;
      runId: string;
      count: number;
      provisional: boolean;
      items: Array<{
        toolName?: string;
        purpose?: ActivityPurpose;
        title: string;
        detail: string;
        status: string;
        provisional: boolean;
        detailRef?: string;
        detailAvailable: boolean;
        fileChange?: NarrativeFileChange;
        summary?: NonNullable<ThreadTranscriptItemView["activity_summary"]>;
        webSearch?: true;
        webEvidence?: NonNullable<ThreadTranscriptItemView["web_evidence"]>;
      }>;
    }
  | {
      id: string;
      kind: "notice";
      tone: "neutral" | "warning" | "success";
      text: string;
      createdAt: string;
      failureOrigin?: { runId: string; sourceRef: string; eventSequence: number };
      stoppedRunID?: string;
    }) & { task?: NarrativeTask };

const toolActivities = new Set<NarrativeToolKind>([
  "search", "read", "edit", "execute", "verify", "plan",
]);

const hiddenHarnessStatuses = new Set([
  "started", "running", "queued", "checkpointed", "selection_drained",
]);

const syntheticContinuation = /^Continue mission at turn \d+ using only the structured tools offered by Go when needed:/u;

export interface LiveNarrativeProjection {
  runId: string;
  snapshot: PublicModelStreamSnapshot | null;
  status: PublicModelStreamStatus;
}

// A pending input predates the work it triggered even when the HTTP submission
// is still waiting. Keep saved rows in place and insert by the input's send time.
export function mergePendingNarrative(entries: NarrativeEntry[], pending: NarrativeEntry[]): NarrativeEntry[] {
  if (!pending.length) return entries;
  const merged = [...entries];
  for (const entry of pending) {
    const sentAt = Date.parse(entry.createdAt);
    const before = merged.findIndex((current) => {
      const createdAt = Date.parse(current.createdAt);
      return createdAt > sentAt || createdAt === sentAt && current.kind !== "user";
    });
    merged.splice(before < 0 ? merged.length : before, 0, entry);
  }
  return merged;
}

interface LiveTranscriptContext {
  identities: Set<string>;
  runOrdinals: Map<string, number>;
  nextRunOrdinal: number;
  commentaryRounds: Set<string>;
  rootMessages: Map<string, ThreadTranscriptActivityItem[]>;
  modelTextTimes: Map<string, { root?: string; other?: string }>;
  activeTasks: Map<string, NarrativeTask>;
}

function compareTranscriptItems(left: ThreadTranscriptItemView, right: ThreadTranscriptItemView,
  leftTime = Date.parse(left.created_at), rightTime = Date.parse(right.created_at)): number {
  const time = leftTime - rightTime;
  if (time !== 0) return time;
  return left.run_ordinal - right.run_ordinal || left.sequence - right.sequence;
}

function orderTranscript(items: ThreadTranscriptActivityItem[]) {
  if (items.length < 2) return { ordered: items, latest: items.at(0) };
  const times = items.map((item) => Date.parse(item.created_at));
  const compare = (a: number, b: number) => compareTranscriptItems(items[a], items[b], times[a], times[b]);
  let latest = 0;
  let sorted = true;
  for (let i = 1; i < items.length; i++) {
    const order = compare(latest, i);
    // Keep the first maximum on ties, including its original object identity.
    if (order < 0) latest = i;
    else if (order !== 0) sorted = false;
  }
  if (sorted) return { ordered: items, latest: items[latest] };
  if (times.some(Number.isNaN)) {
    // NaN compares as a tie in Array.sort; it does not freeze the whole page.
    // Preserve the previous native sort on a copy of the rows for this
    // non-total comparator, without parsing timestamps again.
    const timeByRow = new Map<ThreadTranscriptActivityItem, number>();
    items.forEach((item, i) => timeByRow.set(item, times[i]));
    const ordered = [...items].sort((a, b) => compareTranscriptItems(a, b, timeByRow.get(a)!, timeByRow.get(b)!));
    return { ordered, latest: items[latest], needsNativeMerge: true };
  }
  const ordered = items.map((_, i) => i).sort(compare).map((i) => items[i]);
  return { ordered, latest: items[latest] };
}

/** Index durable identities once, independently of the model's changing output. */
export function prepareThreadNarrative(transcript: ThreadTranscriptActivityItem[], t: LocaleText = (chinese) => chinese) {
  const { ordered, latest, needsNativeMerge } = orderTranscript(transcript);
  return {
    transcript, t,
    entries: projectOrderedNarrative(transcript, ordered, t),
    context: liveTranscriptContext(transcript),
    latest, needsNativeMerge,
  };
}

// A follow-up can be saved while an earlier reply is still streaming. Keep
// one ordered projection for that reply, scoped to this exact durable history.
const replayedText = new WeakMap<ReturnType<typeof prepareThreadNarrative>, {
  t: LocaleText;
  entries: NarrativeEntry[];
  index: number;
}>();

export function projectLiveThreadNarrative(prepared: ReturnType<typeof prepareThreadNarrative>,
  live: LiveNarrativeProjection): NarrativeEntry[] {
  const t = prepared.t;
  const provisional = live.snapshot && live.snapshot.call.run_id === live.runId
    ? projectLiveTranscriptItems(prepared.context, live.snapshot, live.status, t) : [];
  const message = provisional.length === 1 && provisional[0].kind === "model_update" ? provisional[0] : undefined;
  const replay = replayedText.get(prepared);
  if (replay) {
    // The generated ID includes attempt, model attempt and round. Recheck
    // visibility because changing text can suppress a previously visible row.
    const previous = replay.entries[replay.index];
    if (message && replay.t === t && previous.kind === "assistant" && previous.id === message.id &&
      previous.runId === message.run_id && previous.createdAt === message.created_at &&
      !isInternalModelUpdate(message)) {
      const entries = replay.entries.slice();
      entries[replay.index] = { ...previous, text: normalizedText(message) };
      return entries;
    }
    replayedText.delete(prepared);
  }
  if (!provisional.length) return prepared.entries;
  // An earlier stream can split a durable group. Compute the exact order
  // once before reusing it for consecutive text updates of that same call.
  // A malformed durable timestamp makes the comparator non-total: comparing only
  // the latest row cannot prove that appending is equivalent to native sort.
  if (prepared.needsNativeMerge ||
    (prepared.latest && provisional.some((item) => compareTranscriptItems(item, prepared.latest!) < 0))) {
    const entries = projectThreadNarrative(prepared.transcript, live, t);
    if (message && !prepared.context.identities.has(message.id)) {
      const index = entries.findIndex((row) => row.id === message.id);
      const row = entries[index];
      if (row?.kind === "assistant" && row.provisional) {
        const template = entries.slice();
        template[index] = { ...row, text: "" };
        replayedText.set(prepared, { t, entries: template, index });
      }
    }
    return entries;
  }
  const tail = projectThreadNarrative(provisional, undefined, t);
  if (!tail.length) return prepared.entries;
  const previous = prepared.entries.at(-1);
  const first = tail[0];
  if (previous?.kind === "activity" && first.kind === "activity" &&
    previous.activity === first.activity && previous.items.at(-1)?.purpose === first.items[0]?.purpose &&
    previous.runId === first.runId && previous.task?.id === first.task?.id) {
    // The visible group can grow without mutating the cached durable group or
    // any historical leaf (including its original detail/source references).
    const merged: NarrativeEntry = { ...previous,
      title: first.title || previous.title, detail: first.detail || previous.detail,
      status: first.status || previous.status, provisional: previous.provisional || first.provisional,
      count: previous.count + first.count, items: [...previous.items, ...first.items] };
    return [...prepared.entries.slice(0, -1), merged, ...tail.slice(1)];
  }
  return [...prepared.entries, ...tail];
}

function isSyntheticOperatorInput(item: ThreadTranscriptItemView): boolean {
  return syntheticContinuation.test(item.detail?.trim() ?? "");
}

function isInternalModelUpdate(item: ThreadTranscriptItemView): boolean {
  const detail = item.detail?.trim() ?? "";
  return /^mock\s+(?:plan|response)\b/iu.test(detail) || syntheticContinuation.test(detail) ||
    item.kind === "model_call";
}

function isInternalHarnessLifecycle(item: ThreadTranscriptItemView): boolean {
  return item.kind === "model_call" ||
    /^(?:Agent 回合|Supervisor 检查点|Run 状态|模型调用|模型响应)/u.test(item.title.trim());
}

function isArtifactStoragePlaceholder(item: ThreadTranscriptActivityItem): boolean {
  // artifact.created also records ordinary tool output. Its empty audit label
  // is not a model answer or proof of delivery; the actual tool row remains.
  return item.source === "harness" && item.kind === "plan" && item.activity_type === "delivery" &&
    item.stage === "result" && item.status === "completed" && item.durable && !item.provisional &&
    item.title.trim() === "交付物已记录" && !item.detail?.trim() &&
    !item.activity_summary && !item.web_evidence && !item.activity_detail_ref && !item.detail_available;
}

function normalizedText(item: ThreadTranscriptItemView): string {
  const detail = item.detail?.trim() ?? "";
  const title = item.title.trim();
  return detail && detail !== title ? detail : title;
}

function noticeTone(item: ThreadTranscriptItemView): "neutral" | "warning" | "success" {
  const status = (item.status ?? "").toLowerCase();
  if (/(fail|error|block|deny|cancel)/u.test(status)) return "warning";
  if (/(complete|success|pass|deliver|finish)/u.test(status)) return "success";
  return "neutral";
}

/**
 * Turns the durable audit transcript into the small, human-facing story used by v2.
 * Run boundaries, sequence numbers and Harness lifecycle chatter stay available to
 * execution records but never become default conversation rows.
 */
export function projectThreadNarrative(
  transcript: ThreadTranscriptActivityItem[],
  live?: LiveNarrativeProjection,
  t: LocaleText = (chinese) => chinese,
  // Export can resolve full bodies only for saved public messages. Keep
  // activities in the projection even when a prose row is not eligible.
  includeMessage?: (item: ThreadTranscriptActivityItem) => boolean,
): NarrativeEntry[] {
  const provisional = live?.snapshot && live.snapshot.call.run_id === live.runId
    ? projectLiveTranscriptItems(liveTranscriptContext(transcript), live.snapshot, live.status, t) : [];
  const { ordered } = orderTranscript(provisional.length ? [...transcript, ...provisional] : transcript);
  return projectOrderedNarrative(transcript, ordered, t, includeMessage);
}

function projectOrderedNarrative(
  transcript: ThreadTranscriptActivityItem[],
  ordered: ThreadTranscriptActivityItem[],
  t: LocaleText,
  includeMessage?: (item: ThreadTranscriptActivityItem) => boolean,
): NarrativeEntry[] {
  const result: NarrativeEntry[] = [];
  const tasks = narrativeTaskIndex(transcript);
  const noticeEvents = new Set<string>();
  // Durable model-call records carry provider/model identities.
  // Index them by specific attempt (${attempt_id}:${model_attempt}) and by attempt_id.
  // Fallback attribution by bare attempt_id is strictly guarded: it is only used
  // if the attempt uniquely and unambiguously resolves to exactly one model identity.
  const modelBySpecificAttempt = new Map<string, string>();
  const modelsByAttempt = new Map<string, Set<string>>();
  for (const item of transcript) {
    if (item.model && item.attempt_id) {
      if (item.model_attempt) {
        modelBySpecificAttempt.set(`${item.attempt_id}:${item.model_attempt}`, item.model);
      }
      const existing = modelsByAttempt.get(item.attempt_id);
      if (existing) {
        existing.add(item.model);
      } else {
        modelsByAttempt.set(item.attempt_id, new Set([item.model]));
      }
    }
  }
  type ActivityEntry = Extract<NarrativeEntry, { kind: "activity" }>;
  type ActivityLeaf = ActivityEntry["items"][number];
  const canonicalActivities = new Map<string, {
    entry: ActivityEntry;
    leaf: ActivityLeaf;
    stageRank: number;
  }>();
  for (const item of ordered) {
    const taskFields = narrativeTaskFields(item, tasks);
    if (item.tool_name === "office_document" && item.kind === "tool_call" && item.source === "harness" &&
      item.stage === "result" && item.status === "completed" && item.durable_call_id) {
      const images = validImageAttachments(item.images) ? item.images : undefined;
      const attachments = validFileAttachments(item.attachments) ? item.attachments : undefined;
      if (images?.length || attachments?.length) {
        result.push({ id: item.id, kind: "files", files: [], images, attachments, runId: item.run_id, createdAt: item.created_at, ...taskFields });
        continue;
      }
    }
    // The pending question has its own controls above the composer.
    if (item.kind === "tool_call" && item.tool_name === "ask_user" && item.stage !== "blocked" &&
      questionProgressStatuses.has(item.status ?? "")) continue;
    if (item.tool_name === "present" && item.kind === "tool_call") {
      if (item.presented_files?.length && item.durable && !item.provisional && item.source === "harness" &&
        item.stage === "result" && item.status === "completed" && item.durable_call_id) {
        result.push({ id: item.id, kind: "files", files: item.presented_files, runId: item.run_id,
          createdAt: item.created_at, ...taskFields });
      } else if (item.status === "failed" || item.status === "denied") {
        const key = `present:${item.run_id}:${item.durable_call_id || item.canonical_id}`;
        if (!noticeEvents.has(key)) {
          noticeEvents.add(key);
          result.push({ id: item.id, kind: "notice", tone: "warning", text: t("文件交付失败", "File delivery failed"),
            createdAt: item.created_at, ...taskFields });
        }
      }
      continue;
    }
    if (item.sequence === 0 || isArtifactStoragePlaceholder(item)) continue;
    if (item.source === "harness" && item.kind === "tool_call" && !item.tool_name &&
      item.title.trim() === "工具批次完成") continue;
    // Delivery is also used by real model answers. Reclassify only the exact
    // Plan tool, so lifecycle receipts cannot become assistant prose.
    const planTool = item.kind === "tool_call" && item.tool_name === "plan_delivery_propose" &&
      (item.source === "harness" || item.source === "model");
    const activity = planTool ? "plan" : item.activity_type as NarrativeToolKind;
    if (toolActivities.has(activity)) {
      const evidence = safeWebEvidenceNarrative(item, t);
      const fileChange = item.kind === "file_change" ? fileChangeState(item.status) : undefined;
      const leaf = {
        title: (planTool && item.stage === "result" && !item.durable_call_id && !item.stream_item_id &&
          !item.stream_call_id && (!item.canonical_id || item.canonical_id === item.id)
          ? t("规划结果记录", "Plan result") : undefined) ??
          (fileChange ? localizedFileChangeLabels(t)[fileChange] : undefined) ??
          evidence?.title ?? item.activity_summary?.command ??
          safeToolActivityTitle(item.tool_name ?? "", item.title, t),
        purpose: activityPurpose(item.tool_name),
        ...(item.tool_name && item.durable && !item.provisional ? { toolName: item.tool_name } : {}),
        detail: evidence?.detail ?? (item.detail?.trim() === item.tool_name ? "" : item.detail?.trim() ?? ""),
        status: evidence?.status ?? item.status?.trim() ?? item.stage?.trim() ?? "",
        provisional: item.provisional,
        ...(item.activity_detail_ref ? { detailRef: item.activity_detail_ref } : {}),
        detailAvailable: item.detail_available === true && Boolean(item.activity_detail_ref),
        ...(fileChange ? { fileChange } : {}),
        ...(item.activity_summary ? { summary: item.activity_summary } : {}),
        ...(item.tool_name === "web_search" ? { webSearch: true as const } : {}),
        ...(item.web_evidence ? { webEvidence: item.web_evidence } : {}),
      };
      const canonicalKey = `${item.run_id}:${item.canonical_id || item.id}`;
      const stageRank = toolLifecycleStageRank(item.stage);
      const canonical = canonicalActivities.get(canonicalKey);
      if (canonical) {
        if (stageRank >= canonical.stageRank) {
          if (!leaf.detailRef && canonical.leaf.detailRef) {
            leaf.detailRef = canonical.leaf.detailRef;
            leaf.detailAvailable = canonical.leaf.detailAvailable;
          }
          Object.assign(canonical.leaf, leaf);
          canonical.stageRank = stageRank;
          canonical.entry.title = leaf.title || canonical.entry.title;
          canonical.entry.detail = leaf.detail || canonical.entry.detail;
          canonical.entry.status = leaf.status || canonical.entry.status;
          canonical.entry.provisional = canonical.entry.items.some((entry) => entry.provisional);
        }
        continue;
      }
      const previous = result.at(-1);
      if (previous?.kind === "activity" && previous.activity === activity &&
        previous.items.at(-1)?.purpose === leaf.purpose &&
        item.run_id === previous.runId && previous.task?.id === taskFields.task?.id) {
        previous.items.push(leaf);
        previous.count = previous.items.length;
        previous.title = leaf.title || previous.title;
        previous.detail = leaf.detail || previous.detail;
        previous.status = leaf.status || previous.status;
        previous.provisional = previous.provisional || leaf.provisional;
        canonicalActivities.set(canonicalKey, { entry: previous, leaf, stageRank });
      } else {
        const entry: ActivityEntry = {
          id: item.id,
          kind: "activity", ...taskFields,
          activity,
          title: leaf.title,
          detail: leaf.detail,
          status: leaf.status,
          createdAt: item.created_at,
          runId: item.run_id,
          count: 1,
          provisional: item.provisional,
          items: [leaf],
        };
        result.push(entry);
        canonicalActivities.set(canonicalKey, { entry, leaf, stageRank });
      }
      continue;
    }

    if (item.source === "peer" && item.kind === "peer_message" && item.peer_message) {
      result.push({ id: item.id, ...taskFields, kind: "peer", message: item.peer_message, text: item.peer_message.content,
        createdAt: item.created_at, provisional: false });
      continue;
    }

    if (item.source === "operator" || item.kind === "operator_input") {
      if ((includeMessage && !includeMessage(item)) || isSyntheticOperatorInput(item)) continue;
      const images = validImageAttachments(item.images) ? item.images : undefined;
      const attachments = validFileAttachments(item.attachments) ? item.attachments : undefined;
      // A pure attachment has no user-authored text. Do not substitute the queue
      // event's status title as if the user had typed it.
      const text = images?.length || attachments?.length ? item.detail?.trim() ?? "" : normalizedText(item);
      if (text || images?.length || attachments?.length) result.push({ id: item.id, ...taskFields, kind: "user", text, images, attachments,
        branchSourceID: item.durable && !item.provisional && item.status !== "pending" && item.status !== "cancelled" ? item.id : undefined,
        status: item.status, deliveryMode: item.delivery_mode, promotedToMessageID: item.promoted_to_message_id,
        promotedFromMessageID: item.promoted_from_message_id, createdAt: item.created_at, provisional: item.provisional });
      continue;
    }

    if (item.source === "model" || item.activity_type === "delivery") {
      if ((includeMessage && !includeMessage(item)) || isInternalModelUpdate(item)) continue;
      const text = normalizedText(item);
      if (!text) continue;
      const branchSourceID = item.source === "model" && item.kind === "model_update" && item.durable && !item.provisional
        ? item.id : undefined;
      const changeSourceID = item.source_ref?.startsWith("branch-assistant:") ? undefined : branchSourceID;
      let model: string | undefined = item.model;
      if (!model && item.attempt_id) {
        if (item.model_attempt) {
          model = modelBySpecificAttempt.get(`${item.attempt_id}:${item.model_attempt}`);
        }
        // Strict fallback: only attribute by bare attempt_id if the attempt's model identity is uniquely provable.
        if (!model) {
          const attemptModels = modelsByAttempt.get(item.attempt_id);
          if (attemptModels && attemptModels.size === 1) {
            model = attemptModels.values().next().value;
          }
        }
      }
      const previous = result.at(-1);
      // A group starts with its first ID; only rows with the same final/non-final
      // status join it. Its first ID is therefore sufficient for the boundary.
      if (previous?.kind === "assistant" && !previous.provisional && !item.provisional && previous.runId === item.run_id &&
        previous.task?.id === taskFields.task?.id &&
        Boolean(previous.task?.finalMessageID && previous.id === previous.task.finalMessageID) ===
          Boolean(taskFields.task?.finalMessageID && item.id === taskFields.task.finalMessageID)) {
        // A Supervisor may emit the same final answer again while closing its
        // synthetic continuation turn. Keep distinct progress updates, but do
        // not show an identical durable answer twice in the conversation.
        if (previous.text !== text) {
          previous.text = `${previous.text}\n\n${text}`;
          (previous.textMessageIDs ??= [previous.id]).push(item.id);
        }
        (previous.messageIDs ??= [previous.id]).push(item.id);
        previous.branchSourceID = branchSourceID;
        previous.changeSourceID ??= changeSourceID;
        // First-seen attribution wins for a repeated Supervisor closing reply,
        // but a reply that never had one adopts its later sibling's model.
        previous.model ??= model;
      } else {
        result.push({ id: item.id, ...taskFields, kind: "assistant", text,
          messageIDs: [item.id],
          textMessageIDs: [item.id],
          runId: item.run_id,
          branchSourceID,
          changeSourceID,
          ...(model ? { model } : {}),
          createdAt: item.created_at, provisional: item.provisional });
      }
      continue;
    }

    const status = (item.status ?? item.stage ?? "").toLowerCase();
    if (item.activity_type === "approval") continue;
    if (item.source === "harness" && item.kind === "harness_status" &&
      item.activity_type === "checkpoint" && item.stage === "result" && item.status === "turn_limit_reached" &&
      item.verifiable && item.durable && !item.provisional) {
      const eventKey = `${item.run_id}:${item.sequence}:${item.id}`;
      if (!noticeEvents.has(eventKey)) {
        noticeEvents.add(eventKey);
        result.push({ id: item.id, ...taskFields, kind: "notice", tone: "neutral",
          text: t("达到轮数上限，等待继续", "Turn limit reached; waiting to continue"), createdAt: item.created_at });
      }
      continue;
    }
    if (item.source === "harness" && isInternalHarnessLifecycle(item)) continue;
    const tone = noticeTone(item);
    if (item.source === "harness" && tone !== "warning") continue;
    if (hiddenHarnessStatuses.has(status) && noticeTone(item) === "neutral") continue;
    if (tone !== "neutral") {
      const eventKey = `${item.run_id}:${item.sequence}:${item.id}`;
      if (noticeEvents.has(eventKey)) continue;
      noticeEvents.add(eventKey);
      const failureOrigin = item.source === "harness" && item.kind === "harness_status" &&
        item.stage === "blocked" && ["failed", "cancelled"].includes(item.status ?? "") &&
        item.durable && !item.provisional && item.source_ref
        ? { runId: item.run_id, sourceRef: item.source_ref, eventSequence: item.sequence } : undefined;
      const stoppedRunID = item.status === "cancelled" && item.title === "本轮已停止" ? failureOrigin?.runId : undefined;
      result.push({ id: item.id, ...taskFields, kind: "notice", tone: stoppedRunID ? "neutral" : tone,
        text: stoppedRunID ? t("已停止", "Stopped") : localUIMessage(normalizedText(item), t),
        createdAt: item.created_at, ...(failureOrigin ? { failureOrigin } : {}), ...(stoppedRunID ? { stoppedRunID } : {}) });
    }
  }

  return result;
}

function fileChangeState(status: string | undefined): NarrativeFileChange {
  switch (status) {
  case "pending": case "proposed": return "proposed";
  case "approved": return "approved";
  case "completed": case "applied": return "applied";
  case "denied": return "denied";
  case "failed": return "failed";
  default: return "unknown";
  }
}

function safeWebEvidenceNarrative(item: ThreadTranscriptItemView, t: LocaleText): {
  title: string;
  detail: string;
  status: string;
} | undefined {
  if (item.tool_name !== "web_fetch" || !item.web_evidence) return undefined;
  if (item.status === "robots_ignored") return {
    title: item.title === "Full Access 已忽略站点 Robots 限制" ||
      item.title === "Robots 无法验证，已按 Full Access 继续"
      ? (item.title === "Full Access 已忽略站点 Robots 限制" ? t("Full Access 已忽略站点 Robots 限制", "Full Access bypassed the site’s Robots restrictions") : t("Robots 无法验证，已按 Full Access 继续", "Robots could not be verified; continued with Full Access")) : t("网页已抓取（未检查 Robots）", "Page fetched (Robots not checked)"),
    detail: item.title === "Full Access 已忽略站点 Robots 限制"
      ? t("站点禁止抓取；Full Access 仍继续创建了快照", "The site disallows crawling; Full Access continued and created a snapshot")
      : item.title === "Robots 无法验证，已按 Full Access 继续"
        ? t("未能验证站点 Robots 规则；Full Access 仍继续创建了快照", "Could not verify the site's Robots rules; Full Access continued and created a snapshot")
        : t("抓取结果可用，但未验证站点的 Robots 规则", "The fetched content is available, but the site's Robots rules were not verified"),
    status: "robots_ignored",
  };
  switch (item.web_evidence.state) {
  case "fetched": return { title: t("网页已抓取", "Page fetched"), detail: t("已创建可引用的网页快照", "Created a citable page snapshot"), status: "fetched" };
  case "partial": return { title: t("网页已部分抓取", "Page partially fetched"), detail: t("快照内容不完整，请谨慎引用", "The snapshot is incomplete; cite it with care"), status: "partial" };
  case "stale": return { title: t("网页快照已过期", "Page snapshot expired"), detail: t("现有快照可能不再反映当前页面", "The snapshot may no longer reflect the current page"), status: "stale" };
  case "blocked": return item.title === "Robots 规则阻止抓取"
    ? { title: t("Robots 规则阻止抓取", "Robots rules blocked fetching"), detail: t("站点的 Robots 规则不允许本次抓取", "The site's Robots rules disallow this fetch"), status: "blocked" }
    : { title: t("网页抓取被阻止", "Page fetch blocked"), detail: t("未获得可验证的网页内容", "No verifiable page content was obtained"), status: "blocked" };
  case "failed": return { title: t("网页验证不可用", "Page verification unavailable"), detail: t("未能创建可验证的网页快照", "Could not create a verifiable page snapshot"), status: "verification_unavailable" };
  default: return undefined;
  }
}

function toolLifecycleStageRank(stage: ThreadTranscriptItemView["stage"]): number {
  switch (stage) {
  case "result": case "blocked": return 3;
  case "running": return 2;
  case "arguments_ready": return 1;
  default: return 0;
  }
}

function savedModelMessageMatches(context: LiveTranscriptContext, snapshot: PublicModelStreamSnapshot,
  text: string, expectedRound: number): boolean {
  // Tool commentary has a one-based round. A saved root reply inherits the
  // producing call's attempt IDs but no round, and can arrive before the last poll.
  const { run_id, attempt_id, model_attempt, started_at } = snapshot.call;
  if (snapshot.content_kind !== "root_message") {
    return context.commentaryRounds.has(JSON.stringify([run_id, attempt_id, model_attempt, expectedRound]));
  }
  if (!text) return false;
  const candidates = context.rootMessages.get(JSON.stringify([run_id, attempt_id, model_attempt]));
  return candidates?.some((saved) => {
    const detail = saved.detail?.trim();
    if (!detail) return false;
    // runactivity.cleanDetail limits the saved text to 4,096 Unicode code points.
    const matches = (!snapshot.message_complete && detail.startsWith(text)) ||
      (detail.length >= 4_096 && detail.length <= 8_192 && detail.endsWith("…") &&
        Array.from(detail).length === 4_096 && text.startsWith(detail.slice(0, -1)));
    return matches && confirmsAtOrAfter(saved.created_at, started_at);
  }) ?? false;
}

function savedTextMatches(context: LiveTranscriptContext, snapshot: PublicModelStreamSnapshot, text: string) {
  if (!text) return false;
  const { run_id, started_at } = snapshot.call;
  const times = context.modelTextTimes.get(JSON.stringify([run_id, text]));
  if (!times || !isConfirmationTimestamp(started_at)) return false;
  // Unlike a root preview, older commentary still permits the legacy same-run
  // text fallback. Canonical ID and the commentary's own round take priority.
  return (times.root !== undefined && compareTimestamps(times.root, started_at) >= 0) ||
    (snapshot.content_kind !== "root_message" && times.other !== undefined &&
      compareTimestamps(times.other, started_at) >= 0);
}

function projectLiveTranscriptItems(context: LiveTranscriptContext,
  snapshot: PublicModelStreamSnapshot,
  liveStatus: PublicModelStreamStatus, t: LocaleText): ThreadTranscriptActivityItem[] {
  const knownIdentities = context.identities;
  const runOrdinal = context.runOrdinals.get(snapshot.call.run_id) ?? context.nextRunOrdinal;
  const expectedRound = snapshot.call.tool_round + 1;
  // Delta arrival updates the existing row; it does not move that row past a
  // user input sent while the model call was already in progress.
  const createdAt = snapshot.call.started_at;
  const projected: ThreadTranscriptActivityItem[] = [];
  const candidate = context.activeTasks.get(snapshot.call.run_id);
  // A delayed old stream must not become progress for a newer user input.
  const activeTask = candidate?.startedAt && compareTimestamps(snapshot.call.started_at, candidate.startedAt) >= 0
    ? candidate : undefined;
  const taskFields = activeTask ? { task: narrativeTaskSource(activeTask) } : {};
  const text = snapshot.text.trim();
  const messageItem = snapshot.items.find((item) => item.type === "message");
  const messageIdentity = messageItem?.id ??
    `live-message:${snapshot.call.attempt_id}:${snapshot.call.model_attempt}:${expectedRound}`;
  const messageConfirmed = (messageItem ? snapshotItemIsDurable(messageItem, knownIdentities) : false) ||
    savedModelMessageMatches(context, snapshot, text, expectedRound) ||
    savedTextMatches(context, snapshot, text);
  if (text && !messageConfirmed) {
    projected.push({
      ...taskFields, version: "thread_transcript.v1",
      id: `live-message:${snapshot.call.attempt_id}:${snapshot.call.model_attempt}:${expectedRound}`,
      canonical_id: messageIdentity,
      run_id: snapshot.call.run_id,
      run_ordinal: runOrdinal,
      sequence: Number.MAX_SAFE_INTEGER - 2,
      activity_type: "message",
      stage: liveStatus === "finalizing" || snapshot.message_complete ? "result" : "running",
      kind: "model_update",
      source: "model",
      title: snapshot.content_kind === "tool_commentary" ? t("工作进展", "Work progress") : "Universal-Code",
      detail: text,
      status: liveStatus === "finalizing" || snapshot.message_complete ? "completed" : "running",
      verifiable: false,
      instruction_authorized: false,
      attempt_id: snapshot.call.attempt_id,
      model_attempt: snapshot.call.model_attempt,
      tool_round: expectedRound,
      stream_response_id: messageItem?.response_id ?? snapshot.response_id,
      stream_item_id: messageItem?.id,
      provisional: true,
      durable: false,
      created_at: createdAt,
    });
  }

  snapshot.items.filter((item) => item.type === "tool_call").forEach((item, index) => {
    if (snapshotItemIsDurable(item, knownIdentities)) return;
    projected.push({
      ...taskFields, version: "thread_transcript.v1",
      id: `live-tool:${item.id}`,
      canonical_id: item.id,
      run_id: snapshot.call.run_id,
      run_ordinal: runOrdinal,
      sequence: Number.MAX_SAFE_INTEGER - 1,
      position: index + 1,
      activity_type: classifyLiveTool(item.tool_name ?? ""),
      stage: liveToolStage(item.status),
      kind: "tool_call",
      source: "model",
      title: safeToolActivityTitle(item.tool_name ?? "", t("工具执行", "Tool execution"), t),
      detail: liveToolDetail(item.status, item.argument_bytes ?? 0, t),
      status: item.status,
      verifiable: false,
      instruction_authorized: false,
      attempt_id: snapshot.call.attempt_id,
      model_attempt: snapshot.call.model_attempt,
      tool_round: expectedRound,
      tool_name: item.tool_name,
      stream_response_id: item.response_id,
      stream_item_id: item.id,
      stream_call_id: item.call_id,
      durable_call_id: item.durable_call_id,
      provisional: true,
      durable: false,
      created_at: createdAt,
    });
  });
  return projected;
}

function liveTranscriptContext(transcript: ThreadTranscriptActivityItem[]): LiveTranscriptContext {
  const identities = new Set<string>();
  const runOrdinals = new Map<string, number>();
  const commentaryRounds = new Set<string>();
  const rootMessages = new Map<string, ThreadTranscriptActivityItem[]>();
  const modelTextTimes: LiveTranscriptContext["modelTextTimes"] = new Map();
  let maxRunOrdinal = 0;
  for (const item of transcript) {
    if (!runOrdinals.has(item.run_id)) runOrdinals.set(item.run_id, item.run_ordinal);
    maxRunOrdinal = Math.max(maxRunOrdinal, item.run_ordinal);
    for (const identity of [item.id, item.canonical_id, item.source_ref, item.stream_item_id,
      item.stream_call_id, item.durable_call_id]) {
      if (identity) identities.add(identity);
    }
    if (item.source === "model") {
      const root = isSavedRootMessage(item);
      if (item.tool_round != null) {
        commentaryRounds.add(JSON.stringify([item.run_id, item.attempt_id, item.model_attempt, item.tool_round]));
      } else if (root) {
        // Call identifiers identify a group, not an individual saved body.
        const callKey = JSON.stringify([item.run_id, item.attempt_id, item.model_attempt]);
        const candidates = rootMessages.get(callKey);
        if (candidates) candidates.push(item);
        else rootMessages.set(callKey, [item]);
      }
      const text = item.detail?.trim();
      if (text && isConfirmationTimestamp(item.created_at)) {
        const key = JSON.stringify([item.run_id, text]);
        const scope = root ? "root" : "other";
        const times = modelTextTimes.get(key);
        if (!times) modelTextTimes.set(key, { [scope]: item.created_at });
        else if (times[scope] === undefined || compareTimestamps(item.created_at, times[scope]) > 0) {
          times[scope] = item.created_at;
        }
      }
    }
  }
  const activeTasks = new Map<string, NarrativeTask>();
  const ambiguousRuns = new Set<string>();
  for (const task of narrativeTaskIndex(transcript).values()) {
    if (task.state !== "running" || ambiguousRuns.has(task.runId)) continue;
    if (activeTasks.has(task.runId)) { activeTasks.delete(task.runId); ambiguousRuns.add(task.runId); }
    else activeTasks.set(task.runId, task);
  }
  return { identities, runOrdinals, nextRunOrdinal: maxRunOrdinal + 1, commentaryRounds, rootMessages, modelTextTimes, activeTasks };
}

function snapshotItemIsDurable(item: PublicModelStreamSnapshot["items"][number],
  identities: Set<string>): boolean {
  return [item.id, item.call_id, item.durable_call_id]
    .some((identity) => Boolean(identity && identities.has(identity)));
}

function classifyLiveTool(name: string): Exclude<NarrativeToolKind, "plan"> {
  switch (name.toLowerCase()) {
  case "history_search": return "search";
  case "history_read": return "read";
  case "list_workspace": case "workspace_list": case "workspace_glob": case "workspace_grep":
  case "workspace_search": case "code_search": case "search": case "find_files":
  case "github_review_evidence_list": case "code_workspace_symbols": case "code_document_symbols":
  case "code_references": case "code_implementation": case "code_call_hierarchy":
  case "code_type_hierarchy": case "web_search": case "source_search": return "search";
  case "read_file": case "workspace_read": case "workspace_view_image": case "note_get": case "artifact_get":
  case "github_review_evidence_read": case "code_definition": case "code_hover":
  case "code_signature_help": case "web_fetch": case "web_citation": return "read";
  case "replace_file": case "file_edit": case "apply_patch": case "workspace_restore":
  case "workspace_change": case "workspace_apply": case "workspace_delete": return "edit";
  case "verification_record": case "verification_plan": case "ui_evidence": case "run_tests":
  case "code_diagnostics": return "verify";
  default: return "execute";
  }
}

// A browser check and a command can both be "execute" events. Do not
// summarize the whole batch as its last action when they serve different goals.
type ActivityPurpose = "browser" | "skill" | "code";
function activityPurpose(toolName?: string): ActivityPurpose | undefined {
  if (toolName?.startsWith("browser_")) return "browser";
  if (toolName?.startsWith("skill_")) return "skill";
  if (toolName === "run_code") return "code";
}

function safeToolActivityTitle(toolName: string, fallback: string, t: LocaleText): string {
  switch (toolName.toLowerCase()) {
  case "ask_user": return t("发起提问", "Ask a question");
  case "history_search": return t("搜索对话历史", "Search conversation history");
  case "history_read": return t("读取历史原文", "Read original history");
  case "plan_delivery_propose": return t("生成交付计划", "Generate delivery plan");
  case "read_file": case "workspace_read": return t("读取文件", "Read file");
  case "workspace_view_image": return t("查看图片", "View image");
  case "workspace_search": case "workspace_grep": case "workspace_glob": case "code_search":
  case "find_files": return t("搜索工作区", "Search workspace");
  case "workspace_apply": return t("文件应用请求", "File apply request");
  case "workspace_change": case "replace_file": case "file_edit":
  case "apply_patch": return t("文件修改请求", "File change request");
  case "run_tests": case "code_diagnostics": return t("验证", "Verify");
  case "web_search": return t("联网搜索", "Web search");
  case "source_search": return t("搜索专业来源", "Search specialist sources");
  case "web_fetch": return t("抓取网页", "Fetch page");
  case "web_citation": return t("引用网页", "Cite page");
  case "command_runtime": return t("运行命令", "Run command");
  case "list_workspace": case "workspace_list": return t("查看项目文件", "List project files");
  case "skill_read": return t("读取技能说明", "Read skill instructions");
  case "skill_list": return t("查看可用技能", "List available skills");
  case "run_code": return t("运行代码", "Run code");
  case "browser_status": return t("检查浏览器", "Check browser");
  case "browser_navigate": return t("打开网页", "Open page");
  case "browser_snapshot": return t("读取页面结构", "Inspect page");
  case "browser_screenshot": return t("截取页面", "Capture page");
  case "browser_type": return t("填写页面内容", "Type on page");
  case "browser_click": return t("点击页面元素", "Click page element");
  case "browser_scroll": return t("滚动页面", "Scroll page");
  case "browser_move": return t("移动指针", "Move pointer");
  case "browser_key": return t("发送按键", "Send keystroke");
  case "browser_upload": return t("上传文件", "Upload file");
  }
  return toolName || fallback;
}

function liveToolStage(status: string): ThreadTranscriptItemView["stage"] {
  if (status === "ready_for_validation" || status === "completed") return "arguments_ready";
  if (status === "failed" || status === "cancelled") return "blocked";
  return "started";
}

function liveToolDetail(status: string, argumentBytes: number, t: LocaleText): string {
  const state = status === "ready_for_validation" ? t("参数已就绪，等待 Go 验证", "Arguments ready; awaiting Go validation") :
    status === "completed" ? t("准备完成，正在提交 Go 验证", "Preparation finished; submitting for Go validation") :
      status === "failed" ? t("工具请求准备失败", "Tool request preparation failed") : status === "cancelled" ?
        t("工具请求已取消", "Tool request cancelled") : t("正在准备工具请求", "Preparing tool request");
  return argumentBytes > 0 ? t(`${state} · ${argumentBytes} 字节`, `${state} · ${argumentBytes} bytes`) : state;
}
