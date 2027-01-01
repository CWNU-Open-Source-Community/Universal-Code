import type { ReactElement } from "react";
import { LocaleProvider, type UniversalCodeLocale } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { APIRequestError, APIClient } from "../../api/client";
import type { ApprovalPreviewView, ThreadDetailView, ThreadExecutionView, ThreadTranscriptItemView, WorkspaceView } from "../../api/types";
import { V2Conversation } from "./conversation";
import { v2QueryKeys } from "../query-keys";
import { V2RecoveryProvider } from "../recovery-storage";
import { v2FileReferenceKey, type V2FileReference } from "./file-context";
import { fullPermissionNotReadyMessage, localRecoveryDetail } from "../../lib/local-ui-message";

vi.mock("../../hooks/use-run-event-stream", () => ({ useRunEventStream: () => ({ error: null, frames: [] }) }));
vi.mock("../../hooks/use-public-model-stream", () => ({ usePublicModelStream: () => ({ error: null, snapshot: null, status: "waiting" }) }));
vi.mock("./permission-control", () => ({ V2PermissionControl: () => null }));
vi.mock("./run-network-authority-control", () => ({ V2RunNetworkAuthorityControl: () => null }));
vi.mock("./model-route-control", () => ({ V2ModelRouteControl: () => null }));
vi.mock("./agent-browser", () => ({ V2AgentBrowser: () => null }));

const workspaces = [{ id: "workspace-1", name: "Workspace" }] as WorkspaceView[];

function recoveredThread(threadID: string): ThreadDetailView {
  return { thread: { id: threadID, title: `Conversation ${threadID}`, status: "active",
    workspace_id: "workspace-1", composer_state: "ready" },
    last_run: { id: `run-${threadID}`, status: "completed" }, runs: [], mission: {},
  } as unknown as ThreadDetailView;
}

function renderRecovery(submitThreadTurn: ReturnType<typeof vi.fn>, overrides: Partial<APIClient> = {}, scopeID?: string,
  locale: UniversalCodeLocale = "zh-CN") {
  const client = { hasThreadControl: true, submitThreadTurn,
    get: vi.fn((path: string) => Promise.resolve(recoveredThread(path.split("/").at(-1)!))),
    getPage: vi.fn().mockResolvedValue({ items: [], page: { limit: 100 }, requestID: "fixture" }),
    ...overrides,
  } as unknown as APIClient;
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } });
  function Harness() {
    const [threadID, setThreadID] = useState("thread-a");
    const [drafts, setDrafts] = useState<Record<string, string>>({});
    return <QueryClientProvider client={queryClient}>
      <button onClick={() => setThreadID("thread-b")} type="button">Open other task</button>
      <button onClick={() => setThreadID("thread-a")} type="button">Return to original task</button>
      <V2Conversation client={client} threadID={threadID} workspaces={workspaces}
        onArchive={vi.fn()} onManageModels={vi.fn()}
        draft={drafts[threadID] ?? ""} onDraftChange={(next, expected) => setDrafts((current) =>
          expected === undefined || current[threadID] === expected ? { ...current, [threadID]: next } : current)} />
    </QueryClientProvider>;
  }
  return { ...render(scopeID ? <V2RecoveryProvider client={client} scopeID={scopeID}><Harness /></V2RecoveryProvider> : <Harness />, locale), queryClient };
}

async function submitOriginal(user: ReturnType<typeof userEvent.setup>) {
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  await user.type(input, "Original request");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  return input;
}

function failedTurn(message = "This turn could not complete") {
  return new APIRequestError(message, "UNAVAILABLE", 503, "failed-turn", undefined, undefined, true);
}

async function expectDiagnostic(message: string, alert = screen.getByRole("alert")) {
  expect(alert).not.toHaveTextContent(message);
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  try {
    await act(async () => fireEvent.click(within(alert).getByRole("button", { name: "复制错误详情" })));
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining(message));
  } finally { writeText.mockRestore(); }
}

function failureItem(sourceRef: string, sequence: number, detail: string): ThreadTranscriptItemView {
  return { version: "thread_transcript.v1", id: `event-${sequence}`, canonical_id: `event-${sequence}`,
    run_id: "run-thread-a", run_ordinal: 1, sequence, source_ref: sourceRef, activity_type: "message",
    stage: "blocked", kind: "harness_status", source: "harness", title: "本轮执行失败", detail,
    status: "failed", durable: true, provisional: false, verifiable: true,
    instruction_authorized: false, created_at: "2026-09-10T12:00:00Z" };
}

it("shows the Full recovery instruction through the existing durable failure notice", async () => {
  let transcript: ThreadTranscriptItemView[] = [];
  const submit = vi.fn().mockImplementationOnce(() => {
    transcript = [failureItem("full-input", 42, fullPermissionNotReadyMessage)];
    throw new APIRequestError(fullPermissionNotReadyMessage, "FAILED_PRECONDITION", 412, "full-permission-response", undefined, undefined, true,
      { thread_id: "thread-a", run_id: "run-thread-a", message_id: "full-input", event_sequence: 42 });
  });
  renderRecovery(submit, { getPage: vi.fn().mockImplementation(() => Promise.resolve({ items: transcript, page: { limit: 100 }, requestID: "full-permission-transcript" })) });
  await submitOriginal(userEvent.setup());
  await waitFor(() => expect(screen.getAllByText(fullPermissionNotReadyMessage)).toHaveLength(1));
  expect(screen.queryByText(/本轮执行未完成/)).not.toBeInTheDocument();
});

it("shows one localized output limit notice after submission and when reopening the conversation", async () => {
  const detail = "这次输出被截断，未执行其中的操作。请让模型分步继续。";
  const transient = "The model reached its output limit. Ask it to continue in smaller steps.";
  let transcript: ThreadTranscriptItemView[] = [];
  const submit = vi.fn().mockImplementationOnce(() => {
    transcript = [{ ...failureItem("long-file", 42, detail), title: "模型单次输出达到上限" }];
    throw new APIRequestError(transient, "RESOURCE_EXHAUSTED", 429, "output-limit", undefined, undefined, true,
      { thread_id: "thread-a", run_id: "run-thread-a", message_id: "long-file", event_sequence: 42 });
  });
  const open = () => renderRecovery(submit, {
    getPage: vi.fn().mockImplementation(() => Promise.resolve({ items: transcript, page: { limit: 100 }, requestID: "output-page" })),
  }, undefined, "en-US");
  const check = async () => {
    expect(await screen.findByText(/^The response was cut off\./)).toBeInTheDocument();
    expect(screen.getAllByText(/continue in smaller steps/)).toHaveLength(1);
    expect(screen.queryByText(detail)).not.toBeInTheDocument();
  };
  const user = userEvent.setup();
  const current = open();
  await user.type(await screen.findByRole("textbox", { name: "Continue conversation" }), "Create a file");
  await user.click(screen.getByRole("button", { name: "Send message" }));
  await check();
  current.unmount();
  open();
  await check();
  expect(submit).toHaveBeenCalledTimes(1);
});

it.each([
  { stage: "invalid_model_response", detail: "模型答复未通过校验，本轮已结束。此前已完成的操作已保留，可发送新消息继续。",
    transient: "The model returned an invalid response. This turn ended; earlier completed actions are preserved and you can send a new message to continue",
    localized: /^The model returned an invalid response\./ },
  { stage: "payment_required", detail: "模型服务要求付款（HTTP 402）。已完成的操作已保留，请检查账户余额或切换模型。",
    transient: "The model provider requires payment (HTTP 402). Check the account balance or switch models. Completed work is saved.", localized: /^The model provider requires payment \(HTTP 402\)/ },
  { stage: "replay_limit", detail: "这次回复超出本地续接上限（1 MiB）。请降低推理强度或分步继续。",
    transient: "The model response exceeded the local replay limit. Lower the reasoning effort or continue in smaller steps.",
    localized: /^The model response exceeded the local replay limit \(1 MiB\)\. Lower the reasoning effort/ },
])("explains $stage before the transcript arrives and on reopening without replay", async ({ detail, transient, localized }) => {
  const submit = vi.fn().mockRejectedValue(new APIRequestError(transient, "FAILED_PRECONDITION", 412, "invalid-reply",
    undefined, undefined, true, { thread_id: "thread-a", run_id: "run-thread-a", message_id: "input", event_sequence: 42 }));
  const current = renderRecovery(submit);
  await submitOriginal(userEvent.setup());
  expect(await screen.findByText(detail)).toBeVisible();
  expect(screen.queryByText(transient)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "重发原消息" })).not.toBeInTheDocument();
  current.unmount();
  const getPage = vi.fn().mockResolvedValue({ items: [failureItem("input", 42, detail)], page: { limit: 100 }, requestID: "saved" });
  renderRecovery(submit, { getPage }, undefined, "en-US");
  expect(await screen.findByText(localized)).toBeVisible();
  expect(screen.queryByText(detail)).not.toBeInTheDocument();
  expect(submit).toHaveBeenCalledTimes(1);
});

it.each([
  { detail: "审批已保存，但模型没有返回有效答复，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
    localized: /model returned no usable answer/ },
  { detail: "审批已保存，但模型的工具请求未通过校验，该批请求尚未执行。此前已完成的操作仍保留，请查看执行记录。",
    localized: /tool request failed validation\. This batch was not executed/ },
  { detail: "审批已保存。模型服务要求付款（HTTP 402）。已完成的操作已保留，请检查账户余额或切换模型。",
    localized: /model provider requires payment \(HTTP 402\)/ },
  { detail: "审批已保存，后续回复超出本地续接上限（1 MiB）。请降低推理强度或分步继续。",
    localized: /local replay limit \(1 MiB\)\. Lower the reasoning effort/ },
  { detail: "审批已保存，但模型答复格式无效，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
    localized: /model returned an invalid response/ },
])("shows one localized recovery notice after approval for $detail", async ({ detail, localized }) => {
  const standalone = localRecoveryDetail(detail, false, (_, en) => en);
  expect(standalone).toMatch(/^Approval saved\./);
  expect(standalone).toMatch(localized);
  expect(localRecoveryDetail(detail, false, zh => zh)).toBe(detail);
  expect(localRecoveryDetail(detail, true, zh => zh)).not.toContain("审批已保存");
  expect(localRecoveryDetail(detail + "extra", true, (_, en) => en)).toBe(detail + "extra");
  const getPage = vi.fn().mockResolvedValue({ items: [failureItem("handoff", 42, detail)], page: { limit: 100 }, requestID: "notice" });
  const submit = vi.fn();
  renderRecovery(submit, { getPage, get: vi.fn().mockResolvedValue({ ...recoveredThread("thread-a"),
    recovery: { version: "thread_run_recovery.v1", run_id: "run-thread-a", handoff_operation_id: "handoff",
      error_code: "failed_precondition", stop_reason: "failed_precondition", detail,
      quiescent: true, failed_at: "2026-09-10T12:00:00Z" } }) }, undefined, "en-US");
  const recovery = await screen.findByRole("region", { name: "Conversation continuation notice" });
  await within(recovery).findByText(/Approval saved.*stopped/);
  expect(within(recovery).getByText(localized)).toBeVisible();
  expect(screen.getAllByText(/Approval saved/)).toHaveLength(1);
  expect(screen.getAllByText(localized)).toHaveLength(1);
  expect(screen.queryByText(detail)).not.toBeInTheDocument();
  expect(submit).not.toHaveBeenCalled();
});

it("shows the exact approval failure once while retaining another identical historical failure", async () => {
  const detail = "审批已保存，后续执行因模型没有返回有效答复而结束。";
  const transcript = [failureItem("older-handoff", 40, detail), failureItem("current-handoff", 42, detail)];
  const getPage = vi.fn().mockResolvedValue({ items: transcript, page: { limit: 100 }, requestID: "failure-notices" });
  renderRecovery(vi.fn(), { getPage, get: vi.fn().mockResolvedValue({ ...recoveredThread("thread-a"),
    recovery: { version: "thread_run_recovery.v1", run_id: "run-thread-a", handoff_operation_id: "current-handoff",
      error_code: "failed_precondition", stop_reason: "failed_precondition", detail,
      quiescent: true, failed_at: "2026-09-10T12:00:00Z" } }) });
  await screen.findByRole("textbox", { name: "继续对话" });
  await waitFor(() => expect(screen.getAllByText(detail)).toHaveLength(2));
  expect(screen.getByText("审批已保存，后续执行已停止")).toBeInTheDocument();
  expect(screen.getAllByText(detail).filter((node) => node.tagName === "LI")).toHaveLength(1);
  expect(screen.queryByRole("button", { name: /解除暂停|重试核对/ })).not.toBeInTheDocument();
});

it("replaces a submission's generic error only after its exact durable notice loads", async () => {
  const explanation = "本轮执行因模型没有返回有效答复而结束。";
  let transcript: ThreadTranscriptItemView[] = [];
  const getPage = vi.fn().mockImplementation(() => Promise.resolve({ items: transcript, page: { limit: 100 }, requestID: "exact-failure" }));
  const submit = vi.fn().mockImplementationOnce(() => {
    transcript = [failureItem("failed-message", 42, explanation)];
    throw new APIRequestError("empty reply", "FAILED_PRECONDITION", 412, "failed-response", undefined, undefined, true,
      { thread_id: "thread-a", run_id: "run-thread-a", message_id: "failed-message", event_sequence: 42 });
  }).mockResolvedValueOnce({ steering: { id: "next-message" } });
  renderRecovery(submit, { getPage });
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByText(explanation);
  await waitFor(() => expect(screen.queryByText(/本轮执行未完成/)).not.toBeInTheDocument());
  expect(screen.getAllByText(explanation)).toHaveLength(1);
  expect(within(input.closest("form")!).queryByRole("alert")).not.toBeInTheDocument();
  await waitFor(() => expect(input).toHaveValue(""));
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument();
  fireEvent.change(input, { target: { value: "Continue with the correction" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit.mock.calls[1]![2]).not.toBe(submit.mock.calls[0]![2]);
  expect(screen.getAllByText(explanation)).toHaveLength(1);
});

it.each(["absent", "different-message", "different-sequence"])("keeps the local explanation when a failure reference is %s in the loaded transcript", async (scenario) => {
  const transcript = scenario === "absent" ? [] : [failureItem(scenario === "different-message" ? "older-message" : "failed-message",
    scenario === "different-sequence" ? 41 : 42, "An earlier failure")];
  const submit = vi.fn().mockRejectedValue(new APIRequestError("specific current failure", "FAILED_PRECONDITION", 412,
    "failed-response", undefined, undefined, true,
    { thread_id: "thread-a", run_id: "run-thread-a", message_id: "failed-message", event_sequence: 42 }));
  renderRecovery(submit, { getPage: vi.fn().mockResolvedValue({ items: transcript, page: { limit: 100 }, requestID: "unmatched-failure" }) });
  const input = await submitOriginal(userEvent.setup());
  await screen.findByText(/本轮执行未完成/);
  await expectDiagnostic("specific current failure");
  expect(within(input.closest("form")!).queryByRole("alert")).not.toBeInTheDocument();
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(1);
});

it("preserves a newer draft and new file selection when the current input has a sealed failed outcome", async () => {
  let reject!: (reason: unknown) => void;
  const submit = vi.fn().mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail; }));
  const { queryClient } = renderRecovery(submit);
  const key = v2FileReferenceKey("workspace-1", "thread-a");
  const original: V2FileReference = { id: "original-file", path: "README.md", digest: "a".repeat(64), partial: false, redacted: false };
  const later: V2FileReference = { ...original, id: "later-file", path: "notes.md" };
  await act(async () => { queryClient.setQueryData(key, [original]); });
  const input = await submitOriginal(userEvent.setup());
  expect(submit.mock.calls[0]![1]).toMatchObject({ files: [{ source_kind: "workspace_file", path: "README.md", expected_sha256: original.digest }] });
  fireEvent.change(input, { target: { value: "A newer unsent draft" } });
  await act(async () => { queryClient.setQueryData(key, [original, later]); });
  await act(async () => reject(new APIRequestError("sealed execution failure", "FAILED_PRECONDITION", 412,
    "failed-response", undefined, undefined, true,
    { thread_id: "thread-a", run_id: "run-thread-a", message_id: "original-message", event_sequence: 42 })));
  await waitFor(() => expect(queryClient.getQueryData(key)).toEqual([later]));
  expect(input).toHaveValue("A newer unsent draft");
  await expectDiagnostic("sealed execution failure");
  expect(submit).toHaveBeenCalledTimes(1);
});

it("does not clear a draft for a different Thread's sealed failure reference", async () => {
  const submit = vi.fn().mockRejectedValue(new APIRequestError("wrong Thread outcome", "FAILED_PRECONDITION", 412,
    "failed-response", undefined, undefined, true,
    { thread_id: "thread-other", run_id: "run-other", message_id: "other-message", event_sequence: 42 }));
  renderRecovery(submit);
  const input = await submitOriginal(userEvent.setup());
  await screen.findByText(/本轮执行未完成/);
  expect(input).toHaveValue("Original request");
  expect(submit).toHaveBeenCalledTimes(1);
});

it.each(["发送消息", "重试核对"])("does not resubmit a sealed turn or retain its stale draft after %s", async (action) => {
  const failure = new APIRequestError("execution failed", "UNAVAILABLE", 503, "sealed", undefined, undefined, true,
    { thread_id: "thread-a", run_id: "run-thread-a", message_id: "original-message", event_sequence: 42 });
  const submit = vi.fn().mockRejectedValueOnce(new Error("original response lost"))
    .mockRejectedValueOnce(new Error("automatic confirmation lost")).mockRejectedValueOnce(failure)
    .mockResolvedValueOnce({ steering: { id: "new-message" } });
  const { queryClient } = renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(queryClient.isMutating()).toBe(0));
  await screen.findByRole("button", { name: "重试核对" });
  expect(input).toHaveValue("Original request");
  await user.click(screen.getByRole("button", { name: action }));
  await waitFor(() => expect(queryClient.isMutating()).toBe(0));
  expect(submit).toHaveBeenCalledTimes(3);
  expect(submit.mock.calls[2]).toEqual(submit.mock.calls[0]);
  expect(input).toHaveValue("");
  expect(await screen.findByText(/本轮执行未完成/)).toBeVisible();

  fireEvent.change(input, { target: { value: "New requirement" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(4);
  expect(submit.mock.calls[3]![2]).not.toBe(submit.mock.calls[0]![2]);
});

it("does not treat a sealed original-key confirmation as acceptance of a newer request", async () => {
  let rejectOriginal!: (reason: unknown) => void;
  let rejectNew!: (reason: unknown) => void;
  const submit = vi.fn().mockRejectedValueOnce(new Error("original response lost"))
    .mockRejectedValueOnce(new Error("automatic confirmation lost"))
    .mockImplementationOnce(() => new Promise((_resolve, fail) => { rejectOriginal = fail; }))
    .mockImplementationOnce(() => new Promise((_resolve, fail) => { rejectNew = fail; }));
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByRole("button", { name: "重试核对" });
  fireEvent.change(input, { target: { value: "A new requirement" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(3));
  await act(async () => rejectOriginal(new APIRequestError("original turn sealed", "FAILED_PRECONDITION", 412,
    "original-response", undefined, undefined, true,
    { thread_id: "thread-a", run_id: "run-thread-a", message_id: "original-message", event_sequence: 42 })));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(4));
  expect(submit.mock.calls[2]).toEqual(submit.mock.calls[0]);
  expect(submit.mock.calls[3]![2]).not.toBe(submit.mock.calls[0]![2]);
  expect(input).toHaveValue("");
  expect(screen.getByText("A new requirement").closest(".v2-user-turn")).toBeVisible();
  await act(async () => rejectNew(failedTurn("new request failure without sealed reference")));
  await waitFor(() => expect(input).toHaveValue("A new requirement"));
  await expectDiagnostic("new request failure without sealed reference", screen.getAllByRole("alert").at(-1)!);
  expect(input).toHaveValue("A new requirement");
});

it("accepts a prepared input awaiting tool approval without duplicating its draft or submission", async () => {
  const thread = { id: "thread-a", protocol_version: "thread.v1", title: "Read documentation",
    mission_id: "mission-a", workspace_id: "workspace-1", status: "active",
    active_run_id: "run-thread-a", last_run_id: "run-thread-a", version: 1,
    composer_state: "waiting_approval", created_at: "2026-09-10T04:01:45Z",
    updated_at: "2026-09-10T04:01:45Z" };
  const response = { version: "thread_message_submission.v1", thread,
    run_id: "run-thread-a", session_id: "session-a", successor_created: false,
    steering: { id: "steering-a", sequence: 1, status: "pending", prepared: true,
      created_at: "2026-09-10T04:01:45Z" }, replayed: false,
    execution_started: true, model_called: true, tool_called: true, capability_grant: false };
  const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({
    version: "api.v1", request_id: "accepted-prepared-input", data: response,
  }), { status: 202, headers: { "Content-Type": "application/json" } }));
  vi.stubGlobal("fetch", fetchMock);
  const transport = new APIClient("read-secret", "/api/v1", "control-secret");
  const submit = vi.fn(transport.submitThreadTurn.bind(transport));
  const waiting = { ...recoveredThread("thread-a"), thread,
    active_run: { id: "run-thread-a", status: "waiting_approval" } } as unknown as ThreadDetailView;
  renderRecovery(submit, { get: vi.fn().mockResolvedValue(waiting) });
  const input = await submitOriginal(userEvent.setup());
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(1);
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(screen.queryByText(/暂时无法确认这条消息的结果/)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument();
});

it("keeps approvals and questions above the focused editor without interrupting its draft", async () => {
  const runID = "run-thread-a";
  const queueKey = v2QueryKeys.approvals(runID);
  const empty = { run_id: runID, items: [], truncated: false };
  const item = { id: "web-approval", run_id: runID, proposal_id: "web-fetch-authorization-1",
    tool_name: "web_fetch", status: "pending", allowed_actions: ["approve_once", "deny"],
    workspace_id: "", exact_target: "example.org", canonical_url: "https://example.org/", version: 1 };
  const submit = vi.fn();
  const decideApproval = vi.fn();
  const interruptThread = vi.fn();
  const { queryClient } = renderRecovery(submit, {
    hasApprovalControl: true, decideApproval, hasSessionMessages: true,
    hasThreadExecutionRead: true, hasRunExecution: true, interruptThread,
    threadExecution: vi.fn().mockResolvedValue({ version: "thread_execution.v1", thread_id: "thread-a",
      execution_id: "execution-a", state: "running", queued_messages: 0, capability_grant: false }),
    get: vi.fn(async (path: string) => {
      if (path.endsWith("/questions")) return [{ request_id: "ask-area", thread_id: "thread-a", run_id: runID, turn: 1,
        questions: [{ id: "area", question: "Which area?" }] }];
      if (path.endsWith("/mcp-inputs")) return { version: "mcp-input.v1", items: [] };
      return { ...recoveredThread("thread-a"), active_run: { id: runID, status: "waiting_approval" } };
    }) as APIClient["get"],
    approvalQueue: vi.fn().mockResolvedValue(empty),
    approvalPreview: vi.fn().mockImplementation(async (_run: string, approvalID: string) => ({ run_id: runID, approval_id: approvalID, proposal_id: item.proposal_id,
      tool_name: item.tool_name, workspace_id: "", effect: "fetch_public_https", source_current: true,
      redacted: false, truncated: false, fields: [{ name: "url", value: item.canonical_url }] })),
  });
  const user = userEvent.setup();
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  await screen.findByRole("button", { name: "停止当前执行" });
  await user.type(input, "A draft in progress");
  await act(async () => { queryClient.setQueryData(queueKey, { ...empty, items: [item] }); });
  const approvals = await screen.findByRole("region", { name: "待处理审批" });
  const dock = approvals.closest(".v2-approval-dock");
  const question = await screen.findByRole("textbox", { name: "Which area?" });
  expect(dock).toContainElement(question);
  expect(dock?.nextElementSibling).toBe(input.closest(".v2-shared-composer"));
  expect(approvals.closest(".v2-conversation-scroll")).toBeNull();
  expect(input).toBeVisible();
  expect(input).toHaveFocus();
  expect(input).toHaveValue("A draft in progress");
  await user.click(question);
  await user.keyboard("{Escape}");
  expect(interruptThread).not.toHaveBeenCalled();
  await user.type(input, " with edits");
  const first = within(approvals).getByRole("article");
  await act(async () => { queryClient.setQueryData(queueKey, { ...empty, items: [{ ...item, id: "next-request" }] }); });
  await waitFor(() => expect(first).not.toBeInTheDocument());
  expect(within(approvals).getByRole("article")).toBeVisible();
  expect(input).toHaveFocus();
  await act(async () => { queryClient.setQueryData(queueKey, empty); });
  await waitFor(() => expect(approvals).not.toBeInTheDocument());
  expect(screen.getByRole("textbox", { name: "继续对话" })).toBe(input);
  expect(input).toHaveValue("A draft in progress with edits");
  expect(decideApproval).not.toHaveBeenCalled();
  expect(submit).not.toHaveBeenCalled();
});

it("focuses the editor when a failed message is added back to a draft during approval", async () => {
  const user = userEvent.setup();
  const runID = "run-thread-a";
  const approval = { id: "approval-during-recovery", run_id: runID, tool_name: "web_fetch", status: "pending",
    allowed_actions: ["approve_once", "deny"], exact_target: "example.org", version: 1 };
  const { queryClient } = renderRecovery(vi.fn().mockRejectedValue(failedTurn()), {
    hasApprovalControl: true, approvalQueue: vi.fn().mockResolvedValue({ items: [approval] }),
    approvalPreview: vi.fn().mockResolvedValue({ fields: [], source_current: true }),
  });
  const input = await submitOriginal(user);
  await screen.findByText(/本轮执行未完成/);
  fireEvent.change(input, { target: { value: "Unsent opening" } });
  await act(async () => { queryClient.setQueryData(v2QueryKeys.thread("thread-a"), {
    ...recoveredThread("thread-a"), active_run: { id: runID, status: "waiting_approval" },
  }); });
  await screen.findByRole("region", { name: "待处理审批" });
  expect(input).toBeVisible();
  await user.click(screen.getByRole("button", { name: "添加到草稿" }));
  await waitFor(() => expect(input).toHaveFocus());
  expect(input).toHaveValue("Unsent opening\n\nOriginal request");
  expect(screen.getByRole("region", { name: "待处理审批" })).toBeVisible();
});

it("refocuses the same draft after the last confirmed decision even if refreshing the queue fails", async () => {
  const runID = "run-thread-a";
  const empty = { run_id: runID, items: [], truncated: false };
  const approvalQueue = vi.fn().mockResolvedValue(empty);
  const decideApproval = vi.fn().mockResolvedValue({ retry_scheduled: true });
  const items = ["one", "two"].map((id) => ({ id, run_id: runID, tool_name: "web_fetch",
    proposal_id: `web-fetch-authorization-${id}`, status: "pending", allowed_actions: ["approve_once", "deny"],
    workspace_id: "", exact_target: `${id}.example.org`, canonical_url: `https://${id}.example.org/`, version: 1 }));
  const { queryClient } = renderRecovery(vi.fn(), {
    hasApprovalControl: true, decideApproval, approvalQueue,
    get: vi.fn().mockResolvedValue({ ...recoveredThread("thread-a"), active_run: { id: runID, status: "waiting_approval" } }),
    approvalPreview: vi.fn(async (_run: string, id: string): Promise<ApprovalPreviewView> => {
      const item = items.find((entry) => entry.id === id)!;
      return { protocol_version: "approval_queue.v1", run_id: runID, approval_id: id, proposal_id: item.proposal_id, tool_name: item.tool_name,
        workspace_id: "", working_directory: "", effect: "fetch_public_https", source_current: true, redacted: false, truncated: false,
        fields: [{ name: "url", value: item.canonical_url }] };
    }),
  });
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  const user = userEvent.setup();
  await user.type(input, "Kept offline");
  approvalQueue.mockRejectedValue(new Error("Queue offline"));
  await act(async () => { queryClient.setQueryData(v2QueryKeys.approvals(runID), { ...empty, items }); });
  const first = await screen.findByRole("article", { name: /one\.example\.org/ });
  expect(screen.getAllByRole("article")).toHaveLength(1);
  await user.click(within(first).getByRole("button", { name: "拒绝" }));
  expect(await screen.findByText(/Queue offline/)).toBeVisible();
  expect(first).not.toBeInTheDocument();
  const second = await screen.findByRole("article", { name: /two\.example\.org/ });
  expect(second).toBeVisible();
  expect(screen.queryByText("已拒绝读取 one.example.org")).not.toBeInTheDocument();
  expect(input).toBeVisible();
  await user.click(within(second).getByRole("button", { name: "拒绝" }));
  await waitFor(() => expect(input).toHaveFocus());
  expect(second).not.toBeInTheDocument();
  expect(input).toHaveValue("Kept offline");
  expect(decideApproval.mock.calls.map((call) => call[1])).toEqual(["one", "two"]);
});

it("continues a paused task by sending a message without a separate lifecycle action", async () => {
  const submit = vi.fn().mockResolvedValue({ steering: { id: "next-message", status: "committed" } });
  const controlRunLifecycle = vi.fn();
  const paused = { ...recoveredThread("thread-a"), active_run: { id: "run-thread-a", status: "paused" } };
  renderRecovery(submit, { hasRunLifecycle: true, controlRunLifecycle,
    get: vi.fn().mockResolvedValue(paused) });
  const user = userEvent.setup();
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  expect(screen.getByText("已暂停", { exact: true })).toBeInTheDocument();
  expect(screen.getByText("发送消息即可继续，也可以仅解除暂停。")).toBeInTheDocument();
  await user.type(input, "Continue with this requirement");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(1);
  expect(controlRunLifecycle).not.toHaveBeenCalled();
});

it("uses the composer's primary action for stopping and for sending a new requirement", async () => {
  let execution: ThreadExecutionView = { version: "thread_execution.v1", thread_id: "thread-a", execution_id: "execution-a",
    state: "running", queued_messages: 0, capability_grant: false };
  const idle: ThreadExecutionView = { version: "thread_execution.v1", thread_id: "thread-a",
    state: "idle", last_turn_interrupted: true, queued_messages: 0, capability_grant: false };
  let completeStop!: (state: ThreadExecutionView) => void;
  const interruptThread = vi.fn(() => new Promise<ThreadExecutionView>((resolve) => { completeStop = resolve; }));
  let acceptFollowUp!: () => void;
  const submit = vi.fn(() => new Promise((resolve) => {
    acceptFollowUp = () => resolve({ steering: { id: "follow-up", status: "committed" } });
  }));
  const view = renderRecovery(submit, { hasThreadExecutionRead: true, hasRunExecution: true,
    threadExecution: vi.fn(async () => execution), interruptThread });
  const user = userEvent.setup();
  const stop = await screen.findByRole("button", { name: "停止当前执行" });
  const form = within(screen.getByRole("form", { name: "消息编辑器" }));
  expect(form.getByRole("button", { name: "停止当前执行" })).toBe(stop);
  expect(stop).toHaveTextContent(/^$/);
  expect(stop).toHaveAttribute("aria-keyshortcuts", "Escape");
  expect(stop).toHaveAttribute("title", expect.stringContaining("Esc"));
  expect(stop.querySelector("svg")).toHaveAttribute("fill", "currentColor");
  expect(form.queryByRole("button", { name: "发送消息" })).not.toBeInTheDocument();
  const input = form.getByRole("textbox", { name: "继续对话" });
  await user.type(input, "A new requirement");
  expect(screen.queryByRole("button", { name: "停止当前执行" })).not.toBeInTheDocument();
  await user.click(form.getByRole("button", { name: "发送消息" }));
  expect(await form.findByRole("button", { name: "停止当前执行" })).toBeEnabled();
  expect(input).toHaveValue("");
  expect(screen.getByText("A new requirement").closest(".v2-user-turn")).toBeVisible();
  expect(form.queryByRole("button", { name: "编写下一条" })).not.toBeInTheDocument();
  await act(async () => acceptFollowUp());
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledOnce();
  expect(submit).toHaveBeenCalledWith("thread-a", expect.objectContaining({ content: "A new requirement" }),
    expect.any(String));
  await user.click(form.getByRole("button", { name: "停止当前执行" }));
  const stopping = await form.findByRole("button", { name: "正在停止" });
  expect(stopping).toBeDisabled();
  await user.type(input, "Keep my draft{Escape}");
  expect(interruptThread).toHaveBeenCalledOnce();
  expect(interruptThread).toHaveBeenCalledWith("thread-a", "execution-a", "v2-thread-stop-execution-a");
  expect(input).toHaveValue("Keep my draft");
  execution = { ...execution, state: "stopping" };
  await act(async () => completeStop(execution));
  expect(stopping).toBeDisabled();
  execution = idle;
  await act(async () => { await view.queryClient.invalidateQueries({ queryKey: v2QueryKeys.execution("thread-a") }); });
  expect(await form.findByRole("button", { name: "发送消息" })).toBeEnabled();
  expect(await screen.findByText("已停止")).toHaveAttribute("role", "status");
  expect(input).toHaveValue("Keep my draft");
  expect(submit).toHaveBeenCalledOnce();
});

it.each(["record", "receipt"] as const)("announces a stop once in the mounted status region when the %s arrives first", async (first) => {
  const detail = "本轮已停止。已完成的修改和已受理的补充要求已保留，可发送消息继续。";
  const notice: ThreadTranscriptItemView = { ...failureItem("message-a", 42, detail),
    activity_type: "checkpoint", title: "本轮已停止", status: "cancelled" };
  let execution: ThreadExecutionView = { version: "thread_execution.v1", thread_id: "thread-a",
    execution_id: "execution-a", state: "running", queued_messages: 0, capability_grant: false };
  let items: ThreadTranscriptItemView[] = [];
  const view = renderRecovery(vi.fn(), { hasThreadExecutionRead: true, threadExecution: vi.fn(async () => execution),
    getPage: vi.fn().mockImplementation(async () => ({ items, page: { limit: 100 }, requestID: "stop-record" })) });
  await screen.findByRole("textbox", { name: "继续对话" });
  const region = view.container.querySelector<HTMLParagraphElement>('.v2-composer-dock p[role="status"][aria-live="polite"]')!;
  expect(region).toBeEmptyDOMElement();
  const announcements: string[] = [];
  const observer = new MutationObserver(() => { announcements.push(region.textContent ?? ""); });
  observer.observe(region, { childList: true, subtree: true, characterData: true });
  try {
    for (const source of [first, first === "record" ? "receipt" : "record"]) {
      if (source === "record") {
        items = [notice];
        await act(async () => { await view.queryClient.invalidateQueries({ queryKey: v2QueryKeys.transcript("thread-a") }); });
      } else {
        execution = { ...execution, state: "idle", execution_id: undefined, last_turn_interrupted: true };
        await act(async () => { await view.queryClient.invalidateQueries({ queryKey: v2QueryKeys.execution("thread-a") }); });
      }
      await waitFor(() => expect(region).toHaveTextContent("已停止"));
    }
    expect(region).toBeInTheDocument();
    expect(region).toHaveClass("sr-only");
    expect(await screen.findByText("已停止", { selector: "li" })).not.toHaveAttribute("aria-live");
    expect(announcements).toEqual(["已停止"]);
    expect(screen.queryByText(detail)).not.toBeInTheDocument();
  } finally {
    observer.disconnect();
  }
});

it("keeps the draft and retry available when an input Escape does not finish stopping", async () => {
  let execution: ThreadExecutionView = { version: "thread_execution.v1", thread_id: "thread-a", execution_id: "execution-a",
    state: "running", queued_messages: 0, capability_grant: false };
  const interruptThread = vi.fn(async () => {
    execution = { ...execution, state: "stop_failed" };
    return execution;
  });
  const submit = vi.fn();
  renderRecovery(submit, { hasThreadExecutionRead: true, hasRunExecution: true, interruptThread,
    threadExecution: vi.fn(async () => execution) });
  const user = userEvent.setup();
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  await user.type(input, "Unsaved instruction");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
  act(() => {
    fireEvent.keyDown(input, { key: "Escape" });
    fireEvent.keyDown(input, { key: "Escape" });
  });
  const retry = await screen.findByRole("button", { name: "重试停止" });
  expect(retry.closest("form")).toContainElement(input);
  expect(interruptThread).toHaveBeenCalledOnce();
  await user.click(retry);
  await waitFor(() => expect(interruptThread).toHaveBeenCalledTimes(2));
  expect(interruptThread.mock.calls[1]).toEqual(interruptThread.mock.calls[0]);
  expect(input).toHaveValue("Unsaved instruction");
  expect(submit).not.toHaveBeenCalled();
});

it("leaves the send action and editor Escape alone without run control", async () => {
  const interruptThread = vi.fn();
  renderRecovery(vi.fn(), { hasThreadExecutionRead: true, hasRunExecution: false, interruptThread,
    threadExecution: vi.fn().mockResolvedValue({ version: "thread_execution.v1", thread_id: "thread-a",
      execution_id: "execution-a", state: "running", queued_messages: 0, capability_grant: false }) });
  await screen.findByText("正在工作");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "停止当前执行" })).not.toBeInTheDocument();
  fireEvent.keyDown(screen.getByRole("textbox", { name: "继续对话" }), { key: "Escape" });
  expect(interruptThread).not.toHaveBeenCalled();
});

it.each(["stopping", "stop_failed"] as const)("keeps a draft editable while %s prevents a new submission", async (state) => {
  const submit = vi.fn();
  renderRecovery(submit, { hasThreadExecutionRead: true,
    threadExecution: vi.fn().mockResolvedValue({ version: "thread_execution.v1", thread_id: "thread-a",
      state, execution_id: "execution-a", queued_messages: 1, capability_grant: false }) });
  const user = userEvent.setup();
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  await user.type(input, "Next requirement");
  await screen.findByText(state === "stopping"
    ? "正在停止"
    : "停止尚未完成。请重试停止，确认后再发送；已受理的要求会保留。");
  expect(input).toHaveValue("Next requirement");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  expect(submit).not.toHaveBeenCalled();
});

it("lets a known failed turn continue through the ordinary composer with a fresh key", async () => {
  const submit = vi.fn().mockRejectedValueOnce(failedTurn()).mockResolvedValueOnce({ steering: { id: "next-message" } });
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByText(/本轮执行未完成/);
  expect(submit).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument();
  fireEvent.change(input, { target: { value: "Continue with this new requirement" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(2);
  expect(submit.mock.calls[1]![1]).toMatchObject({ content: "Continue with this new requirement" });
  expect(submit.mock.calls[1]![2]).not.toBe(submit.mock.calls[0]![2]);
  expect(screen.queryByText(/本轮执行未完成/)).not.toBeInTheDocument();
  expect(within(input.closest("form")!).queryByRole("alert")).not.toBeInTheDocument();
});

it("automatically confirms a lost response with its original key and preserves an edited draft on the same page", async () => {
  let confirm!: (result: unknown) => void;
  const submit = vi.fn().mockRejectedValueOnce(new TypeError("Failed to fetch"))
    .mockImplementationOnce(() => new Promise((resolve) => { confirm = resolve; }));
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByText(/正在核对上次提交/);
  fireEvent.change(input, { target: { value: "A newer draft" } });
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  await act(async () => confirm({ steering: { id: "original-message" }, replayed: true }));
  await waitFor(() => expect(screen.queryByText(/正在核对上次提交/)).not.toBeInTheDocument());
  expect(submit.mock.calls[1]).toEqual(submit.mock.calls[0]);
  expect(screen.getByRole("textbox", { name: "继续对话" })).toBe(input);
  expect(input).toHaveValue("A newer draft");
  expect(within(input.closest("form")!).queryByRole("alert")).not.toBeInTheDocument();
});

it("automatically resolves an unknown response to a known failure without forcing a recovery action", async () => {
  const submit = vi.fn().mockRejectedValueOnce(new Error("response lost"))
    .mockRejectedValueOnce(failedTurn()).mockResolvedValueOnce({ steering: { id: "next-message" } });
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByText(/本轮执行未完成/);
  expect(submit.mock.calls[1]).toEqual(submit.mock.calls[0]);
  fireEvent.change(input, { target: { value: "Continue" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(input).toHaveValue(""));
  expect(submit).toHaveBeenCalledTimes(3);
  expect(submit.mock.calls[2]![2]).not.toBe(submit.mock.calls[0]![2]);
});

it("checks the original unknown intent before sending an edited requirement and does not duplicate an accepted original", async () => {
  let confirm!: (result: unknown) => void;
  const submit = vi.fn().mockRejectedValueOnce(new Error("first response lost"))
    .mockRejectedValueOnce(new Error("automatic confirmation lost"))
    .mockImplementationOnce(() => new Promise((resolve) => { confirm = resolve; }))
    .mockResolvedValueOnce({ steering: { id: "new-message" } });
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByRole("button", { name: "重试核对" });
  fireEvent.change(input, { target: { value: "Changed requirement" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(3));
  expect(submit.mock.calls[2]).toEqual(submit.mock.calls[0]);
  expect(submit.mock.calls.every((call) => call[1].content === "Original request")).toBe(true);
  fireEvent.change(input, { target: { value: "A still newer draft" } });
  await act(async () => confirm({ steering: { id: "original-message" }, replayed: true }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(4));
  expect(submit.mock.calls[3]![1]).toMatchObject({ content: "Changed requirement" });
  expect(submit.mock.calls[3]![2]).not.toBe(submit.mock.calls[0]![2]);
  expect(input).toHaveValue("A still newer draft");
});

it("retains the edited request without sending it when automatic confirmation remains unknown", async () => {
  const submit = vi.fn().mockRejectedValue(new Error("connection unavailable"));
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  await screen.findByRole("button", { name: "重试核对" });
  expect(submit).toHaveBeenCalledTimes(2);
  fireEvent.change(input, { target: { value: "New unsent draft" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "重试核对" })).toBeEnabled());
  expect(submit).toHaveBeenCalledTimes(4);
  expect(submit.mock.calls.every((call) => JSON.stringify(call) === JSON.stringify(submit.mock.calls[0]))).toBe(true);
  expect(input).toHaveValue("New unsent draft");
  await expectDiagnostic("connection unavailable");
  expect(within(input.closest("form")!).queryByRole("alert")).not.toBeInTheDocument();
});

it("clears a stale Composer error after repeated original-key confirmation eventually succeeds", async () => {
  const first = new APIRequestError("generic precondition response", "FAILED_PRECONDITION", 412, "old-server");
  const submit = vi.fn().mockRejectedValueOnce(first).mockRejectedValueOnce(new Error("automatic recheck lost"))
    .mockRejectedValueOnce(new Error("manual recheck lost"))
    .mockResolvedValueOnce({ steering: { id: "original-message" }, replayed: true });
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  const form = input.closest("form")!;
  await screen.findByRole("button", { name: "重试核对" });
  await expectDiagnostic("automatic recheck lost");
  expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "重试核对" }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(4));
  await waitFor(() => expect(within(form).queryByRole("alert")).not.toBeInTheDocument());
  expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "继续对话" })).toBe(input);
  expect(submit).toHaveBeenCalledTimes(4);
  expect(submit.mock.calls.every((call) => JSON.stringify(call) === JSON.stringify(submit.mock.calls[0]))).toBe(true);
});

it("attributes an old confirmation error to its original key even when Send was clicked with a new draft", async () => {
  const submit = vi.fn().mockRejectedValueOnce(new Error("original response lost"))
    .mockRejectedValueOnce(new Error("automatic confirmation lost"))
    .mockRejectedValueOnce(new Error("Thread message response violated its continuation contract"))
    .mockRejectedValueOnce(new Error("Thread message response violated its continuation contract"))
    .mockResolvedValueOnce({ steering: { id: "original-message" }, replayed: true })
    .mockRejectedValue(new Error("The new request has a different failure"));
  renderRecovery(submit);
  const user = userEvent.setup();
  const input = await submitOriginal(user);
  const form = input.closest("form")!;
  await screen.findByRole("button", { name: "重试核对" });
  fireEvent.change(input, { target: { value: "New unsent draft" } });
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "重试核对" })).toBeEnabled());
  expect(submit).toHaveBeenCalledTimes(4);
  await expectDiagnostic("Thread message response violated its continuation contract");
  expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  expect(input).toHaveValue("New unsent draft");

  await user.click(screen.getByRole("button", { name: "重试核对" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument());
  await waitFor(() => expect(within(form).queryByRole("alert")).not.toBeInTheDocument());
  expect(screen.getByRole("textbox", { name: "继续对话" })).toBe(input);
  expect(input).toHaveValue("New unsent draft");
  expect(submit).toHaveBeenCalledTimes(5);
  expect(submit.mock.calls.every((call) => JSON.stringify(call) === JSON.stringify(submit.mock.calls[0]))).toBe(true);

  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByRole("button", { name: "重试核对" });
  expect(submit).toHaveBeenCalledTimes(7);
  expect(submit.mock.calls[5]![2]).not.toBe(submit.mock.calls[0]![2]);
  expect(submit.mock.calls[5]![1]).toMatchObject({ content: "New unsent draft" });
  await expectDiagnostic("The new request has a different failure");
  expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  expect(input).toHaveValue("New unsent draft");
});

const insertCases = ["persistent", "memory"].flatMap((store) =>
  ["accepted", "rejected", "retyped"].map((scenario) => ({ store, scenario })));

it.each(insertCases)("inserts saved text after returning to a pending turn ($store, $scenario)", async ({ store, scenario }) => {
  let finish!: () => void;
  const submit = vi.fn().mockImplementation(() => new Promise((resolve, reject) => {
    finish = () => scenario === "rejected" ? reject(new APIRequestError("Not queued", "CONFLICT", 409, "request", false))
      : resolve({ steering: { id: "sent-message" } });
  }));
  let load!: () => void;
  const saved = { message_id: "saved-input", content: "Earlier prompt" };
  const read = new Promise((resolve) => { load = () => resolve(saved); });
  const message: ThreadTranscriptItemView = { version: "thread_transcript.v1", id: saved.message_id, canonical_id: saved.message_id,
    run_id: "run-thread-a", run_ordinal: 1, sequence: 1, source: "operator", kind: "operator_input", stage: "result",
    activity_type: "message", title: "Input", detail: saved.content, status: "committed", durable: true, provisional: false,
    verifiable: true, instruction_authorized: false, created_at: "2026-09-10T12:00:00Z" };
  const { queryClient } = renderRecovery(submit, {
    baseURL: "/api/v1",
    get: vi.fn().mockImplementation(async (path: string) => {
      if (path === "/threads/thread-a/messages/saved-input") return read;
      return path.endsWith("/questions") ? [] : recoveredThread(path.split("/")[2]);
    }),
    getPage: vi.fn().mockImplementation(async (path: string) => ({
      items: path === "/threads/thread-a/transcript" ? [message] : [], page: { limit: 100 }, requestID: "history",
    })),
  }, store === "persistent" ? `pending-insert-${scenario}` : undefined);
  const editor = () => screen.getByRole("textbox", { name: "继续对话" });
  const user = userEvent.setup();
  await submitOriginal(user);
  await waitFor(() => expect(editor()).toHaveValue(""));
  await user.click(screen.getByRole("button", { name: "Open other task" }));
  await screen.findByText("Conversation thread-b");
  fireEvent.change(editor(), { target: { value: "Other draft" } });
  await user.click(screen.getByRole("button", { name: "Return to original task" }));
  await screen.findByText("Conversation thread-a");
  expect(editor()).toHaveValue("");
  expect(queryClient.isMutating()).toBe(1);
  await user.click(screen.getByRole("button", { name: "回填文字到输入框" }));
  if (scenario === "retyped") fireEvent.change(editor(), { target: { value: "Original request" } });
  await act(async () => load());
  const expected = scenario === "retyped" ? "Original request\n\nEarlier prompt" : saved.content;
  await waitFor(() => expect(editor()).toHaveValue(expected));
  const edited = scenario === "retyped" ? `${expected} with edits` : expected;
  if (scenario === "retyped") fireEvent.change(editor(), { target: { value: edited } });
  await act(async () => finish());
  await waitFor(() => expect(queryClient.isMutating()).toBe(0));
  expect(editor()).toHaveValue(edited);
  if (scenario === "rejected") {
    await user.click(await screen.findByRole("button", { name: "添加到草稿" }));
    expect(editor()).toHaveValue("Earlier prompt\n\nOriginal request");
  }
  await user.click(screen.getByRole("button", { name: "Open other task" }));
  await screen.findByText("Conversation thread-b");
  expect(editor()).toHaveValue("Other draft");
  await user.click(screen.getByRole("button", { name: "Return to original task" }));
  await screen.findByText("Conversation thread-a");
  expect(editor()).toHaveValue(scenario === "rejected" ? "Earlier prompt\n\nOriginal request" : edited);
  expect(submit).toHaveBeenCalledTimes(1);
});

it("does not block another thread while a stopped request is being checked", async () => {
  let finish!: (value: unknown) => void;
  const inspect = vi.fn().mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
  const submit = vi.fn().mockRejectedValueOnce(new APIRequestError("interrupted", "CANCELLED", 499))
    .mockResolvedValueOnce({ steering: { id: "other-thread-message" } });
  renderRecovery(submit, { baseURL: "/api/v1", inspectThreadTurnRequest: inspect }, "late-interrupt-check");
  const user = userEvent.setup();
  const original = await submitOriginal(user);
  await screen.findByText("正在核对消息…");
  expect(screen.queryByText("已停止")).not.toBeInTheDocument();
  expect(inspect).toHaveBeenCalledWith("thread-a", submit.mock.calls[0][2], undefined);
  fireEvent.change(original, { target: { value: "New request" } });
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "Open other task" }));
  await screen.findByText("Conversation thread-b");
  const other = await screen.findByRole("textbox", { name: "继续对话" });
  await user.type(other, "Other task");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  expect(submit.mock.calls[1][0]).toBe("thread-b");
  await act(async () => finish({ kind: "turn", workspace_id: "workspace-1", thread_id: "thread-a",
    state: "not_received", settled: false }));
  expect(screen.queryByRole("button", { name: "重试核对" })).not.toBeInTheDocument();
});

it("does not clear another task's error or draft when an automatic confirmation returns late", async () => {
  let confirm!: (result: unknown) => void;
  const submit = vi.fn().mockRejectedValueOnce(new Error("response lost"))
    .mockImplementationOnce(() => new Promise((resolve) => { confirm = resolve; }))
    .mockRejectedValueOnce(failedTurn("Other task failed"));
  renderRecovery(submit);
  const user = userEvent.setup();
  await submitOriginal(user);
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  await user.click(screen.getByRole("button", { name: "Open other task" }));
  await screen.findByText("Conversation thread-b");
  const otherInput = screen.getByRole("textbox", { name: "继续对话" });
  await user.type(otherInput, "Original request");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  const otherForm = otherInput.closest("form")!;
  const otherError = await screen.findByRole("alert");
  expect(otherError).toHaveTextContent("本轮执行未完成，可发送新消息继续。");
  expect(within(otherForm).queryByRole("alert")).not.toBeInTheDocument();
  await act(async () => confirm({ steering: { id: "original-message" }, replayed: true }));
  expect(screen.getByRole("alert")).toBe(otherError);
  await expectDiagnostic("Other task failed", otherError);
  expect(otherInput).toHaveValue("Original request");
  expect(submit.mock.calls[0]![0]).toBe("thread-a");
  expect(submit.mock.calls[2]![0]).toBe("thread-b");
});

// Retain textarea coverage through the supported plain-text editing mode.
beforeEach(() => localStorage.setItem("universal-code.composer-plain-text", "true"));

function render(ui: ReactElement, locale: UniversalCodeLocale) {
  window.localStorage.setItem("universal-code.locale.v1", locale);
  return renderComponent(ui, { wrapper: LocaleProvider });
}
