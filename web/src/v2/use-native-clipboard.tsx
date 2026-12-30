import { useLocale , type LocaleText } from "../lib/locale";
import { useEffect, useMemo, useReducer } from "react";
import type { WorkspaceImageAttachment } from "../api/image-attachments";
import type { WorkspaceFileAttachment } from "../api/file-attachments";
import { desktopClipboardFilesAvailable, inspectDesktopClipboardFiles, parseDesktopClipboardFilesResult,
  pasteDesktopClipboardFiles, type DesktopClipboardFilesResult } from "../lib/desktop-bridge";
import { useV2RecoveryStore, type V2RecoveryStore } from "./recovery-storage";

interface NativePasteIntent {
  version: "v2_native_clipboard_recovery.v1";
  workspaceID: string;
  threadID: string;
  operationKey: string;
  createdAt: string;
  result?: DesktopClipboardFilesResult;
  observation?: boolean;
  added?: boolean;
  // Only present when a later receipt has both acknowledged and new items.
  addedIDs?: string[];
}
interface NativeClipboardProps {
  workspaceID: string;
  threadID?: string;
  disabled?: boolean;
  onImported: (images: WorkspaceImageAttachment[], attachments: WorkspaceFileAttachment[]) => boolean;
  captureImport?: () => NativeClipboardProps["onImported"];
}
const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && !Array.isArray(value);
const identity = (value: unknown): value is string => typeof value === "string" && /^[\w.-]{1,256}$/u.test(value);
const errorText = (error: unknown, t: LocaleText) => error instanceof Error && error.message ? error.message : t("原生粘贴结果暂时无法确认，请保留原记录。", "Native paste is unconfirmed. Keep the original record.");

type Receipts = Pick<DesktopClipboardFilesResult, "images" | "attachments">;
const receiptIDs = ({ images, attachments }: Receipts) =>
  [...images.map(({ id }) => `image:${id}`), ...attachments.map(({ id }) => `file:${id}`)];
const acknowledgedIDs = (intent: NativePasteIntent) => intent.added && intent.result ? intent.addedIDs ?? receiptIDs(intent.result) : [];
function remaining(intent: NativePasteIntent): Receipts {
  const done = new Set(acknowledgedIDs(intent));
  return { images: intent.result?.images.filter(({ id }) => !done.has(`image:${id}`)) ?? [],
    attachments: intent.result?.attachments.filter(({ id }) => !done.has(`file:${id}`)) ?? [] };
}
const commonReceiptFields = ["id", "workspace_id", "sha256", "byte_size", "name", "mime_type"] as const;
function containsReceipts(next: Receipts, previous: Receipts) {
  const covers = <T,>(items: T[], old: T[], fields: readonly (keyof T)[]) =>
    old.every((item) => items.some((candidate) => fields.every((field) => candidate[field] === item[field])));
  return covers(next.images, previous.images, [...commonReceiptFields, "width", "height"]) &&
    covers(next.attachments, previous.attachments, [...commonReceiptFields, "readability", "text_sha256", "text_bytes", "redacted", "reason"]);
}

function extendReceipt(current: NativePasteIntent, result: DesktopClipboardFilesResult, observation: boolean): NativePasteIntent | null {
  const known = current.result;
  if (known && !current.observation) return null;
  if (observation && known?.status === "partial" && result.status === "partial") {
    // InspectClipboardFiles reads one slot at a time. An omitted ID is not a
    // retraction: retain first-seen order and add only new IDs of each kind.
    const appendNew = <T extends { id: string }>(seen: T[], incoming: T[]) =>
      [...seen, ...incoming.filter((item) => !seen.some(({ id }) => id === item.id))];
    const union = { ...known, images: appendNew(known.images, result.images), attachments: appendNew(known.attachments, result.attachments) };
    if (!containsReceipts(union, result)) return null; // Same typed ID, conflicting immutable metadata.
    if (union.images.length === known.images.length && union.attachments.length === known.attachments.length) return null;
    // Two individually valid observations must still fit one native batch.
    result = parseDesktopClipboardFilesResult(union, current.workspaceID, true);
  } else if (known && !containsReceipts(result, known)) return null; // A final reply must account for every known item.
  const added = acknowledgedIDs(current);
  return { ...current, result, observation, addedIDs: added.length > 0 && added.length < receiptIDs(result).length ? added : undefined };
}

function readIntents(store: V2RecoveryStore | null, prefix: string, workspaceID: string, threadID: string, t: LocaleText): { entries: Array<[string, NativePasteIntent]>; error: string | null } {
  if (!store) return { entries: [], error: null };
  const entries: Array<[string, NativePasteIntent]> = [];
  let invalid = false;
  for (const [key, value] of store.entries<unknown>(prefix)) {
    let valid = record(value) && Object.keys(value).every((field) => ["version", "workspaceID", "threadID", "operationKey", "createdAt", "result", "observation", "added", "addedIDs"].includes(field)) &&
      value.version === "v2_native_clipboard_recovery.v1" && value.workspaceID === workspaceID && value.threadID === threadID &&
      identity(value.operationKey) && value.operationKey.length >= 16 && key === prefix + value.operationKey &&
      typeof value.createdAt === "string" && Number.isFinite(Date.parse(value.createdAt)) &&
      (value.observation === undefined || typeof value.observation === "boolean") && (value.added === undefined || typeof value.added === "boolean");
    let result: DesktopClipboardFilesResult | undefined;
    if (valid && record(value) && value.result !== undefined) {
      try { result = parseDesktopClipboardFilesResult(value.result, workspaceID, value.observation === true); } catch { valid = false; }
    }
    if (valid && record(value) && (value.added === true || value.addedIDs !== undefined)) {
      const ids = result ? receiptIDs(result) : [];
      const addedIDs = value.addedIDs;
      valid = value.added === true && ids.length > 0 && (addedIDs === undefined || (Array.isArray(addedIDs) &&
        addedIDs.length > 0 && addedIDs.length < ids.length && new Set(addedIDs).size === addedIDs.length &&
        addedIDs.every((id) => typeof id === "string" && ids.includes(id))));
    }
    if (!valid) { store.reject(key); invalid = true; } else entries.push([key, value as unknown as NativePasteIntent]);
  }
  try { store.assertReadable(prefix); } catch (error) { return { entries, error: errorText(error, t) }; }
  return { entries: entries.sort((a, b) => a[1].createdAt.localeCompare(b[1].createdAt)), error: invalid ? t("原生粘贴恢复记录无效，原记录已保留。", "The native paste recovery record is invalid. The original record is kept.") : null };
}

// The caller routes a single explicit paste event here only after DOM File
// handling has declined it. No keyboard/default text edit is intercepted here.
export function useNativeClipboard({ workspaceID, threadID = "", disabled = false, onImported, captureImport }: NativeClipboardProps) {
  const { t } = useLocale();
  const store = useV2RecoveryStore();
  const [, redraw] = useReducer((value: number) => value + 1, 0);
  const scope = useMemo(() => ({ prefix: `native-clipboard:${JSON.stringify([workspaceID, threadID])}:`,
    busy: new Set<string>(), observed: new Set<string>(), error: null as string | null }), [workspaceID, threadID, store]);
  const available = desktopClipboardFilesAvailable();
  const state = readIntents(store, scope.prefix, workspaceID, threadID, t);
  const entryKey = state.entries.map(([key]) => key).join("|");
  useEffect(() => store?.subscribePrefix?.(scope.prefix, redraw), [store, scope]);

  const currentIntent = (key: string, intent: NativePasteIntent) => {
    const latest = readIntents(store, scope.prefix, workspaceID, threadID, t);
    return latest.error ? undefined : latest.entries.find(([savedKey, saved]) =>
      savedKey === key && saved.operationKey === intent.operationKey && saved.createdAt === intent.createdAt)?.[1];
  };
  useEffect(() => {
    if (!store || !available || state.error) return;
    for (const [key, intent] of state.entries) {
      if (scope.busy.has(key) || scope.observed.has(key) || (intent.result && !intent.observation)) continue;
      scope.observed.add(key); scope.busy.add(key); redraw();
      void inspectDesktopClipboardFiles(workspaceID, intent.operationKey).then((result) => {
        const current = currentIntent(key, intent);
        const saved = current && extendReceipt(current, result, true);
        if (saved) store.write(key, saved);
      }).catch((error) => { scope.error = errorText(error, t); }).finally(() => { scope.busy.delete(key); redraw(); });
    }
    // Scope objects keep late replies/errors attached to their original page.
    // Each original key is inspected at most once per mount, never polled.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [store, scope, available, entryKey]);

  const addSaved = (key: string, intent: NativePasteIntent, callback = onImported) => {
    const current = currentIntent(key, intent);
    if (!store || !current?.result || !intent.result) return false;
    const pending = remaining(current);
    // A stale button must not add files that weren't shown when it was clicked.
    if (!containsReceipts(remaining(intent), pending) || !(pending.images.length || pending.attachments.length)) return false;
    const added = callback(pending.images, pending.attachments);
    // Draft persistence and journal settlement are separate writes. Do not
    // recreate a record explicitly dismissed or replaced during the callback.
    const latest = currentIntent(key, current);
    if (!latest?.result || !containsReceipts(latest.result, current.result)) return false;
    const done = new Set(acknowledgedIDs(latest));
    const applied = receiptIDs(pending).filter((id) => !done.has(id));
    if (!applied.length) return false;
    for (const id of applied) done.add(id);
    const allAdded = done.size === receiptIDs(latest.result).length;
    store.write(key, { ...latest, added: true, addedIDs: allAdded ? undefined : [...done] });
    if (latest.result.batch_complete && allAdded) store.remove(key);
    return added;
  };

  // A true result acknowledges an actual addition, not just an accepted gesture.
  const onPasteFallback = async (): Promise<boolean> => {
    if (disabled || !workspaceID || !available || scope.busy.size) return false;
    scope.error = null;
    if (!store) { scope.error = t("当前连接不能保存粘贴恢复记录，请使用选择文件。", "This connection cannot save paste recovery records. Use Choose files."); redraw(); return false; }
    const before = readIntents(store, scope.prefix, workspaceID, threadID, t);
    if (before.error || before.entries.length) { scope.error = before.error ?? t("请先核对上一次粘贴结果，再粘贴新文件。", "Check the previous paste result before pasting more files."); redraw(); return false; }
    const operationKey = `native-paste-${crypto.randomUUID()}`;
    const key = scope.prefix + operationKey;
    const intent: NativePasteIntent = { version: "v2_native_clipboard_recovery.v1", workspaceID, threadID, operationKey, createdAt: new Date().toISOString() };
    let capturedOnImported: NativeClipboardProps["onImported"];
    try { capturedOnImported = captureImport?.() ?? onImported; store.assertReadable(scope.prefix); store.write(key, intent); }
    catch (error) { scope.error = errorText(error, t); redraw(); return false; }
    scope.busy.add(key); scope.observed.add(key); redraw();
    try {
      const result = await pasteDesktopClipboardFiles(workspaceID, operationKey);
      const current = currentIntent(key, intent);
      if (!current || (current.result && !current.observation)) return false;
      const saved = extendReceipt(current, result, false);
      if (!saved) {
        scope.error = t("本次粘贴结果与已保存的附件不一致。原记录已保留，请核对。", "This paste reply does not match the saved attachments. The original record was kept for review.");
        return false;
      }
      store.write(key, saved);
      if (result.status === "unsupported") {
        store.remove(key); scope.error = t("此平台没有原生文件粘贴支持，请使用选择文件。", "Native file paste is unavailable on this platform. Use Choose files.");
      } else if (result.status === "empty") { store.remove(key); }
      else {
        if (result.rejected.length) scope.error = result.rejected.map((item) => `${item.name}：${item.message}`).join("；");
        const pending = remaining(saved);
        if (pending.images.length || pending.attachments.length) return addSaved(key, saved, capturedOnImported);
        store.remove(key);
      }
    } catch (error) { scope.error = errorText(error, t); }
    finally { scope.busy.delete(key); redraw(); }
    return false;
  };

  const dismiss = (key: string, intent: NativePasteIntent) => {
    const current = currentIntent(key, intent);
    if (!store || scope.busy.has(key) || !current) return;
    // Finishing an old review must not discard newer, unseen saved files.
    if (!containsReceipts(remaining(intent), remaining(current))) { redraw(); return; }
    try { store.remove(key); scope.error = null; } catch (error) { scope.error = errorText(error, t); }
    redraw();
  };
  const error = state.error ?? scope.error;
  const notice = (error || state.entries.length > 0) ? <div className="v2-composer-attachment-notice" role="status">
    {error && <p>{error}</p>}
    {state.entries.map(([key, intent]) => {
      const pending = remaining(intent), canAdd = Boolean(pending.images.length || pending.attachments.length);
      const settled = intent.added && !canAdd, result = intent.result;
      const shown = canAdd ? pending : result;
      const busy = scope.busy.has(key);
      return <div key={key}>
        <p>{busy ? t("正在核对本次粘贴。", "Checking this paste operation.") : settled ? t("已加入找到的附件，原批次是否完整仍待确认。核对附件列表后，可点击“结束本次粘贴核对”。", "Found attachments were added, but the original batch may be incomplete. Check the attachment list, then select Finish paste review.") : result?.batch_complete ?
          t("附件已保存。点击“加入已保存的附件”放入当前消息。", "Attachments are saved. Select Add saved attachments to include them in this message.") : canAdd ? t("已找到原请求保存的附件，原批次是否完整仍待确认。可点击“加入已保存的附件”放入当前消息。", "Saved attachments from the original request were found, but the batch may be incomplete. Select Add saved attachments to include them.") : t("原粘贴结果尚待确认，暂未找到已保存的附件。可点击“不加入本条消息”结束本次核对。", "The paste result is unconfirmed and no saved attachments were found. Select Leave out of this message to finish this review.")}</p>
        {shown && (shown.images.length > 0 || shown.attachments.length > 0) && <ul>{[...shown.images, ...shown.attachments].map((item) => <li key={`${"width" in item ? "image" : "file"}:${item.id}`}>{item.name || t("图片", "Image")}</li>)}</ul>}
        <div className="v2-composer-attachment-actions">
          {canAdd && <button type="button" className="compact-command" disabled={busy || disabled} onClick={() => {
            try { addSaved(key, intent); scope.error = null; } catch (error) { scope.error = errorText(error, t); } redraw();
          }}>{t("加入已保存的附件", "Add saved attachments")}</button>}
          <button type="button" className="compact-command" disabled={busy} onClick={() => dismiss(key, intent)}>{settled ? t("结束本次粘贴核对", "Finish paste review") : t("不加入本条消息", "Leave out of this message")}</button>
        </div>
        {settled && <p>{t("已加入的附件仍在草稿中，可在附件卡片移除。", "Added attachments remain in the draft. Remove them from their attachment cards.")}</p>}
      </div>;
    })}
  </div> : null;
  return { onPasteFallback, pending: state.entries.length > 0, busy: scope.busy.size > 0, error, notice };
}
