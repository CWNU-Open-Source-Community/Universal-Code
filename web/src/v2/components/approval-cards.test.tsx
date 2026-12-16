import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { APIClient } from "../../api/client";
import type { ApprovalPreviewView, ApprovalQueueItemView, ApprovalQueueView } from "../../api/types";
import { v2QueryKeys } from "../query-keys";
import { V2ApprovalCards } from "./approval-cards";

afterEach(() => vi.unstubAllGlobals());

function pending(overrides: Partial<ApprovalQueueItemView> = {}): ApprovalQueueItemView {
  return {
    action_class: "public_https_fetch",
    allowed_actions: ["approve_once", "approve_for_thread", "deny"],
    canonical_url: "https://arxiv.org/abs/2608.13637",
    capability_grant: false,
    created_at: "2026-09-02T00:00:00Z",
    exact_target: "arxiv.org",
    id: "approval-web-fetch-1",
    mode: "per_call",
    process_execution_enabled: false,
    proposal_id: "web-fetch-authorization-1",
    run_id: "run-1",
    session_id: "session-1",
    status: "pending",
    tool_name: "web_fetch",
    updated_at: "2026-09-02T00:00:00Z",
    version: 1,
    workspace_id: "",
    ...overrides,
  };
}

function renderCards(item: ApprovalQueueItemView, previewOverrides: Partial<ApprovalPreviewView> = {}, onReviewFile = vi.fn(),
  additional: { item: ApprovalQueueItemView; preview: Partial<ApprovalPreviewView> }[] = []) {
  const requests = [{ item, preview: previewOverrides }, ...additional];
  const approvalQueue = vi.fn().mockResolvedValue({
    protocol_version: "approval_queue.v1", run_id: "run-1", items: requests.map((request) => request.item),
    truncated: false, process_execution_enabled: false,
    session_grant_created: false, capability_grant: false,
  });
  const decideApproval = vi.fn().mockResolvedValue({
    version: "approval_control.v1", run_id: "run-1", approval_id: item.id,
    proposal_id: item.proposal_id, tool_name: item.tool_name,
    action: "approve_for_thread", status: "approved", replayed: false,
    process_execution_enabled: false, shell_execution_enabled: false,
    docker_execution_enabled: false, workspace_write_applied: false,
    session_grant_created: false, capability_grant: false,
    execution_resumed: true, retry_completed: true,
  });
  const approvalPreview = vi.fn(async (_runID: string, id: string) => {
    const request = requests.find((entry) => entry.item.id === id)!;
    const item = request.item;
    return {
      protocol_version: "approval_queue.v1", run_id: "run-1", approval_id: item.id,
      proposal_id: item.proposal_id, tool_name: item.tool_name, workspace_id: item.workspace_id,
      effect: item.tool_name === "web_fetch" ? "fetch_public_https" : "dry_run",
      working_directory: item.tool_name === "web_fetch" ? "" : ".",
      fields: item.tool_name === "web_fetch"
        ? [{ name: "url", value: item.canonical_url }]
        : [{ name: "command", value: "echo inspection-only" }],
      source_current: true, redacted: false, truncated: false, ...request.preview,
    };
  });
  const client = { hasApprovalControl: true, approvalQueue, decideApproval, approvalPreview,
  } as unknown as APIClient;
  const queryClient = new QueryClient({ defaultOptions: {
    queries: { retry: false }, mutations: { retry: false },
  } });
  render(<QueryClientProvider client={queryClient}>
    <V2ApprovalCards client={client} runID="run-1" threadID="thread-1" onReviewFile={onReviewFile} />
  </QueryClientProvider>);
  return { decideApproval, approvalPreview, approvalQueue, queryClient, onReviewFile };
}

async function showDetails(user: ReturnType<typeof userEvent.setup>, card = within(document.body)) {
  await user.click(card.getByRole("button", { name: "审批选项" }));
  await user.click(card.getByRole("menuitem", { name: "请求详情" }));
}

async function openGrantLimits() {
  await userEvent.click(await screen.findByRole("button", { name: "审批选项" }));
  const option = screen.getByRole("menuitem", { name: "本次执行的限时、限次审批" });
  await waitFor(() => expect(option).toBeEnabled());
  await userEvent.click(option);
}

function renderReadOnlyCards(item: ApprovalQueueItemView | null = pending(),
  previewOverrides: Partial<ApprovalPreviewView> = {}, failure: "queue" | "preview" | null = null) {
  const queue = { protocol_version: "approval_queue.v1", run_id: "run-1", items: item ? [item] : [],
    truncated: false, process_execution_enabled: false, session_grant_created: false, capability_grant: false };
  const preview = item && { protocol_version: "approval_queue.v1", run_id: "run-1", approval_id: item.id,
    proposal_id: item.proposal_id, tool_name: item.tool_name, workspace_id: item.workspace_id,
    effect: item.tool_name === "command_runtime" ? "command_process" : "fetch_public_https",
    working_directory: "", fields: [{ name: "summary", value: "Read-only exact proposal [REDACTED]" }],
    source_current: true, redacted: true, truncated: false, ...previewOverrides };
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    const isPreview = String(url).endsWith("/preview");
    if (init?.method !== "GET") throw new Error("Unexpected approval mutation");
    const failed = failure === (isPreview ? "preview" : "queue");
    return new Response(JSON.stringify(failed
      ? { version: "api.v1", request_id: "readonly-failure", error: { code: "UNAVAILABLE", message: "Read unavailable" } }
      : { version: "api.v1", request_id: "readonly-approval", data: isPreview ? preview : queue }),
    { status: failed ? 503 : 200, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetchMock);
  const client = new APIClient("test-read", "/api/v1");
  const decideApproval = vi.spyOn(client, "decideApproval");
  const view = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2ApprovalCards client={client} runID="run-1" threadID="thread-1" />
  </QueryClientProvider>);
  return { ...view, fetchMock, decideApproval, restoreReads: () => { failure = null; } };
}

describe("V2ApprovalCards", () => {
  it.each([
    pending(),
    pending({ tool_name: "command_runtime", action_class: "command_process",
      allowed_actions: ["approve_once", "approve_for_run", "deny"], canonical_url: undefined, exact_target: undefined }),
    pending({ status: "approved", allowed_actions: ["approve_for_thread"], version: 2 }),
  ])("shows the exact proposal for a read-only $tool_name/$status connection without decision controls", async (item) => {
    const { fetchMock, decideApproval } = renderReadOnlyCards(item);
    expect(await screen.findByText("Read-only exact proposal [REDACTED]")).toBeVisible();
    expect(screen.getByRole("region", { name: "待处理审批" })).toBeVisible();
    expect(screen.getByText(/当前连接可以查看审批/)).toBeVisible();
    expect(screen.getByText("敏感内容已脱敏，请按可见内容核对操作。")).toBeVisible();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("spinbutton")).not.toBeInTheDocument();
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/v1/runs/run-1/approvals", `/api/v1/runs/run-1/approvals/${item.id}/preview`,
    ]);
    expect(fetchMock.mock.calls.every(([, init]) => init?.method === "GET" &&
      new Headers(init.headers).get("Authorization") === "Bearer test-read")).toBe(true);
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it("leaves no placeholder after successfully reading an empty queue", async () => {
    const { container, fetchMock } = renderReadOnlyCards(null);
    expect(screen.getByRole("status")).toHaveClass("sr-only");
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("reports a failed queue read and retries with the read token", async () => {
    const { fetchMock, decideApproval, restoreReads } = renderReadOnlyCards(pending(), {}, "queue");
    expect(await screen.findByRole("alert")).toHaveTextContent("无法读取待审批操作");
    restoreReads();
    await userEvent.click(screen.getByRole("button", { name: "重试审批队列" }));
    expect(await screen.findByText("Read-only exact proposal [REDACTED]")).toBeVisible();
    expect(fetchMock.mock.calls.filter(([url]) => url.endsWith("/approvals"))).toHaveLength(2);
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it("retains the queue and retries a failed exact preview read without submitting a decision", async () => {
    const { decideApproval, restoreReads } = renderReadOnlyCards(pending(), {}, "preview");
    expect(await screen.findByText("操作预览读取失败，请重新读取后确认批准范围。")).toBeVisible();
    expect(screen.getByRole("heading", { name: /arxiv\.org/ })).toBeVisible();
    restoreReads();
    await userEvent.click(screen.getByRole("button", { name: "重试操作预览" }));
    expect(await screen.findByText("Read-only exact proposal [REDACTED]")).toBeVisible();
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it.each([false, true])("shows a stale read-only preview with truncated=%s without offering a decision", async (truncated) => {
    const { decideApproval } = renderReadOnlyCards(pending(), { source_current: false, truncated });
    expect(await screen.findByText(truncated ? "预览超过显示上限，需读取完整内容后再批准。" : "操作已变化或审批已处理，请刷新最新状态。")).toBeVisible();
    expect(screen.getByRole("button", { name: "刷新操作预览" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /允许一次|本对话允许|拒绝/ })).not.toBeInTheDocument();
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it("reviews each command with explicit bounded Run limits and preserves retry intent", async () => {
    const item = pending({tool_name:"command_runtime",action_class:"command_process",allowed_actions:["approve_once","approve_for_run","deny"],canonical_url:undefined,exact_target:undefined});
    const {decideApproval}=renderCards(item,{effect:"command_process",fields:[{name:"review_scope",value:"local verification"}]});
    await openGrantLimits();
    const button=await screen.findByRole("button",{name:"确认本条命令并计入有界审批"});
    await userEvent.clear(screen.getByLabelText("有界审批命令次数"));
    await userEvent.type(screen.getByLabelText("有界审批命令次数"),"9");
    expect(button).toBeDisabled();
    await userEvent.clear(screen.getByLabelText("有界审批命令次数"));
    await userEvent.type(screen.getByLabelText("有界审批命令次数"),"3");
    await userEvent.click(button);
    await waitFor(()=>expect(decideApproval).toHaveBeenCalledTimes(1));
    expect(decideApproval.mock.calls[0]?.[2]).toEqual({version:"approval_control.v1",action:"approve_for_run",grant_ttl_seconds:120,grant_max_uses:3});
  });

  it("keeps the original limits for a matching active Run scope", async () => {
    const item=pending({tool_name:"command_runtime",action_class:"command_process",allowed_actions:["approve_once","approve_for_run","deny"],canonical_url:undefined,exact_target:undefined});
    const {decideApproval}=renderCards(item,{effect:"command_process",fields:[{name:"grant_ttl_seconds",value:"300"},{name:"grant_max_uses",value:"4"},{name:"grant_uses_remaining",value:"2"},{name:"grant_expires_at",value:"2026-10-03T16:00:00Z"}]});
    await openGrantLimits();
    const button=await screen.findByRole("button",{name:"确认本条命令并计入有界审批"});
    await waitFor(()=>expect(screen.getByLabelText("有界审批有效秒数")).toHaveValue(300));
    expect(screen.getByLabelText("有界审批有效秒数")).toBeDisabled();
    expect(screen.getByLabelText("有界审批命令次数")).toHaveValue(4);
    expect(screen.getByLabelText("有界审批命令次数")).toBeDisabled();
    await userEvent.click(button);
    expect(decideApproval.mock.calls[0]?.[2]).toEqual({version:"approval_control.v1",action:"approve_for_run",grant_ttl_seconds:300,grant_max_uses:4});
  });
  it("navigates to the same file proposal from the keyboard without deciding approval", async () => {
    const item = pending({ tool_name: "create_file", action_class: "workspace_write", proposal_id: "exact-edit",
      workspace_id: "original-workspace", allowed_actions: ["deny"], canonical_url: undefined, exact_target: undefined });
    const { onReviewFile, decideApproval } = renderCards(item, { effect: "file_review_required", source_current: false,
      fields: [{ name: "path", value: "same.txt" }] });
    const button = await screen.findByRole("button", { name: "审阅差异" });
    screen.getByRole("article", { name: /same\.txt/ }).focus();
    await userEvent.keyboard("{Enter}");
    expect(onReviewFile).toHaveBeenCalledWith({ runID: "run-1", editID: "exact-edit", workspaceID: "original-workspace" }, button);
    expect(screen.queryByRole("button", { name: "批准一次" })).not.toBeInTheDocument();
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it("keeps a move target, keyboard review and an optional denial reason with the correct queued file", async () => {
    const user = userEvent.setup();
    const path = "packages/desktop/integration/reviews/with-a-long-component-name/config.json";
    const item = pending({ id: "approval-move", tool_name: "move_file", proposal_id: "move-edit", workspace_id: "ws",
      allowed_actions: ["deny"], canonical_url: undefined, exact_target: undefined });
    const second = { ...item, id: "approval-replace", tool_name: "replace_file", proposal_id: "replace-edit" };
    const { onReviewFile, decideApproval } = renderCards(item, { effect: "file_review_required", fields: [
      { name: "operation", value: "move" }, { name: "path", value: path }, { name: "destination_path", value: "new/config.json" },
    ] }, vi.fn(), [{ item: second, preview: { effect: "file_review_required", fields: [
      { name: "operation", value: "replace" }, { name: "path", value: "README.md" },
    ] } }]);
    const move = within(await screen.findByRole("article", { name: /移动前.*config\.json/ }));
    const replace = within(await screen.findByRole("article", { name: /应用前.*README\.md/ }));
    expect(move.getByText(path)).toBeVisible();
    expect(move.getByText("new/config.json")).toBeVisible();
    expect(replace.queryByText("replace")).not.toBeInTheDocument();
    expect(replace.queryByText("工作目录")).not.toBeInTheDocument();
    expect(replace.queryByLabelText("replace_file 的拒绝原因")).not.toBeInTheDocument();
    const review = move.getByRole("button", { name: "审阅差异" });
    review.focus();
    await user.keyboard("{Enter}");
    expect(onReviewFile).toHaveBeenCalledWith({ runID: "run-1", editID: "move-edit", workspaceID: "ws" }, review);
    await showDetails(user, replace);
    expect(replace.getByText("ws")).toBeVisible();
    await user.click(replace.getByText("拒绝理由"));
    await user.tab();
    expect(replace.getByRole("textbox")).toHaveFocus();
    await user.keyboard("Keep the original");
    expect(move.queryByLabelText("move_file 的拒绝原因")).not.toBeInTheDocument();
    await user.click(replace.getByRole("button", { name: "拒绝" }));
    expect(decideApproval).toHaveBeenCalledWith("run-1", second.id, { version: "approval_control.v1", action: "deny", reason: "Keep the original" }, expect.any(String));
  });

  it("shows the full multiline command, its target and declared permissions before opening the exact request", async () => {
    const script = "Write-Output 'first'\nWrite-Output 'second'";
    const directory = "C:\\Projects\\long workspace path";
    const payload = JSON.stringify({ version: "command-runtime.v2", action: "run", commands: [
      { profile: "powershell", script, working_directory: directory, network: "host", credentials: "none",
        environment: [{ name: "MODE", value: "review" }], stdin_policy: "closed" },
    ], failure_policy: "fail_fast" });
    renderCards(pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "deny"] }),
      { effect: "command_process", working_directory: "", fields: [{ name: "intent", value: payload }] });
    expect((await screen.findByText(/Write-Output 'first' Write-Output 'second'/)).textContent).toBe(script);
    expect(screen.getByText("终端 · PowerShell")).toBeVisible();
    expect(screen.getByText(directory)).toBeVisible();
    expect(screen.getByText("host")).toBeVisible();
    expect(screen.getByText('[{"name":"MODE","value":"review"}]')).toBeVisible();
    expect(screen.queryByText(payload)).not.toBeInTheDocument();
    await showDetails(userEvent.setup());
    expect(screen.getByText(payload)).toBeVisible();
  });

  it("identifies the interpreter for each script in a mixed batch", async () => {
    const script = "echo $env:PATH";
    const commands = ["bash", "powershell"].map((profile) => ({
      version: "command-runtime.v2", profile, script, working_directory: ".", environment: [], stdin_policy: "closed",
      close_initial_stdin: true, timeout_milliseconds: 1000, output: { inline_bytes: 4096, artifact_bytes: 4096 },
      network: "disabled", credentials: "none", purpose: "Print an environment setting",
    }));
    const intent = JSON.stringify({ version: "command-runtime.v2", action: "run", commands, failure_policy: "fail_fast", max_bytes: 4096 });
    renderCards(pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "deny"] }),
      { effect: "command_process", fields: [{ name: "intent", value: intent }] });
    const lines = await screen.findAllByText(script);
    expect(lines).toHaveLength(2);
    expect(screen.getByText("终端")).toBeVisible();
    const entries = lines.map((line) => within(line.closest<HTMLElement>(".v2-approval-command-entry")!));
    expect(entries[0].getByText("Bash")).toBeVisible();
    expect(entries[1].getByText("PowerShell")).toBeVisible();
  });

  it("shows the bound question above the literal command and makes the same risk scope available at grant confirmation", async () => {
    const user = userEvent.setup();
    const question = "允许我读取 example.com 的网页响应头吗？";
    const scope = JSON.stringify({ risk_kinds: ["network"], network_targets: ["example.com"], network_purpose: "Read response headers" });
    const intent = JSON.stringify({ version: "command-runtime.v2", action: "run", commands: [{ profile: "process",
      executable: "curl.exe", arguments: ["--head", "--max-time", "10", "https://example.com"], purpose: question }] });
    const { decideApproval } = renderCards(pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "approve_for_run", "deny"] }),
      { effect: "command_process", working_directory: "", fields: [{ name: "action", value: "run" },
        { name: "intent", value: intent }, { name: "review_scope", value: scope }] });
    const card = within(await screen.findByRole("article", { name: question }));
    expect(card.getByText("终端")).toBeVisible();
    expect(card.getByRole("heading", { name: question })).toBeVisible();
    expect(card.getByText("curl.exe --head --max-time 10 https://example.com").closest("pre")).toBeVisible();
    expect(card.getAllByRole("button").map((button) => button.textContent)).toEqual(["拒绝Esc", "允许一次⏎", ""]);
    expect(card.queryByText(scope)).not.toBeInTheDocument();
    await showDetails(user, card);
    expect(card.getByText(scope)).toBeVisible();
    await user.keyboard("{Escape}");
    expect(card.queryByRole("region", { name: "请求详情" })).not.toBeInTheDocument();
    await openGrantLimits();
    expect(within(card.getByRole("group", { name: "授权限额" })).getByText(scope)).toBeVisible();
    expect(decideApproval).not.toHaveBeenCalled();
  });

  it("keeps argv boundaries and displays a declarative purpose in its original language", async () => {
    const purpose = "Inspect the supplied literal arguments.";
    const args = ["", "two words", 'a"b', "$TERM", "first\nsecond", "name\u202etxt"];
    const intent = JSON.stringify({ version: "command-runtime.v2", action: "run", commands: [
      { profile: "process", executable: "/bin/tool", arguments: args, purpose },
    ] });
    renderCards(pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "deny"] }),
      { effect: "command_process", fields: [{ name: "intent", value: intent }] });
    const line = await screen.findByText(/^\/bin\/tool /);
    expect(line.textContent).toBe('/bin/tool "" "two words" "a\\"b" "$TERM" "first\\nsecond" "name\\u202etxt"');
    expect(screen.getByRole("heading", { name: "允许运行这条命令？" })).toBeVisible();
    expect(screen.queryByText(purpose)).not.toBeInTheDocument();
    await showDetails(userEvent.setup());
    expect(screen.getByText(purpose)).toBeVisible();
  });

  it("keeps ambiguous script/argv data visible as an exact request without promoting its text into the question", async () => {
    const intent = JSON.stringify({ version: "command-runtime.v2", action: "run", commands: [
      { profile: "powershell", script: "Write-Output okay", executable: "another-tool", arguments: [3], purpose: "Use the other proposal?" },
    ] });
    renderCards(pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "deny"] }),
      { effect: "command_process", fields: [{ name: "intent", value: intent }] });
    expect(await screen.findByText(intent)).toBeVisible();
    expect(screen.getByRole("heading", { name: "允许运行这条命令？" })).toBeVisible();
    expect(screen.queryByRole("heading", { name: "Use the other proposal?" })).not.toBeInTheDocument();
  });

  it("routes Enter and Escape only to the focused proposal and lets the menu handle its own keys", async () => {
    const user = userEvent.setup();
    const other = pending({ id: "other-approval", proposal_id: "other-proposal", exact_target: "example.com", canonical_url: "https://example.com/" });
    const { decideApproval } = renderCards(pending(), {}, vi.fn(), [{ item: other, preview: {} }]);
    await screen.findByText("https://example.com/");
    const first = screen.getByRole("article", { name: /arxiv\.org/ });
    expect(screen.getAllByRole("article")).toHaveLength(1);
    expect(screen.getByText("1 / 2")).toBeVisible();
    await user.keyboard("{Enter}{Escape}");
    const trigger = within(first).getByRole("button", { name: "审批选项" });
    trigger.focus();
    await user.keyboard("{ArrowUp}");
    expect(within(first).getByRole("menuitem", { name: "请求详情" })).toHaveFocus();
    await user.keyboard("{ArrowUp}");
    expect(within(first).getByRole("menuitem", { name: "请求详情" })).toHaveFocus();
    expect(within(first).getByRole("button", { name: /本对话允许.*arxiv\.org/ })).toBeEnabled();
    await user.keyboard("{Escape}");
    expect(trigger).toHaveFocus();
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "下一条网页请求" }));
    expect(first).not.toBeVisible();
    const second = screen.getByRole("article", { name: /example\.com/ });
    second.focus();
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(decideApproval).not.toHaveBeenCalled();
    await user.keyboard("{Enter}");
    expect(decideApproval).toHaveBeenCalledWith("run-1", other.id, { version: "approval_control.v1", action: "approve_once" }, expect.any(String));
    const previous = screen.queryByRole("button", { name: "上一条网页请求" });
    if (previous) await user.click(previous);
    const current = await screen.findByRole("article", { name: /arxiv\.org/ });
    current.focus();
    await user.keyboard("{Escape}");
    expect(decideApproval).toHaveBeenCalledWith("run-1", pending().id, { version: "approval_control.v1", action: "deny" }, expect.any(String));
    expect(decideApproval).toHaveBeenCalledTimes(2);
  });

  it("keeps an interrupted read warning with its request and clears it when the run moves on", async () => {
    const first = pending();
    const next = pending({ id: "next-approval", proposal_id: "next-proposal", exact_target: "example.org", canonical_url: "https://example.org/" });
    const { approvalQueue, queryClient, decideApproval } = renderCards(first, {}, vi.fn(), [{ item: next, preview: {} }]);
    decideApproval.mockResolvedValueOnce({ retry_scheduled: false, retry_completed: false, execution_resumed: false });
    await screen.findByText(next.canonical_url!);
    const firstCard = within(screen.getByRole("article", { name: /arxiv\.org/ }));
    const nextCard = within(screen.getByText(next.canonical_url!).closest("article")!);
    const queueKey = v2QueryKeys.approvals("run-1");
    const queue = queryClient.getQueryData<ApprovalQueueView>(queueKey)!;
    async function refreshQueue(items: ApprovalQueueItemView[]) {
      approvalQueue.mockResolvedValue({ ...queue, items });
      await act(() => queryClient.invalidateQueries({ queryKey: queueKey }));
    }

    await userEvent.click(firstCard.getByRole("button", { name: "允许一次" }));
    const message = "决定已保存，任务尚未恢复。";
    expect(await screen.findByText(message)).toBeVisible();
    expect(nextCard.queryByText(message)).not.toBeInTheDocument();
    await refreshQueue([]);
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.getByText(message)).toBeVisible();
    await refreshQueue([next]);
    await screen.findByText(next.canonical_url!);
    expect(screen.queryByText(message)).not.toBeInTheDocument();
    await refreshQueue([]);
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByText(message)).not.toBeInTheDocument();
  });

  it.each(["failed", "not_started", undefined])("keeps guidance when command continuation is %s", async (state) => {
    const item = pending({ tool_name: "command_runtime", allowed_actions: ["approve_once", "deny"] });
    const { approvalQueue, decideApproval } = renderCards(item, { effect: "command_process" });
    await screen.findByText("echo inspection-only");
    approvalQueue.mockResolvedValue({ items: [] });
    decideApproval.mockResolvedValueOnce({ continuation: state ? { state } : undefined });
    await userEvent.click(screen.getByRole("button", { name: "允许一次" }));
    expect(await screen.findByRole("status")).toHaveTextContent("后续执行尚未完成。请查看工作记录。");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("keeps a failed decision actionable and removes it silently after a confirmed retry", async () => {
    const { approvalQueue, decideApproval } = renderCards(pending());
    await screen.findByText(pending().canonical_url!);
    decideApproval.mockRejectedValueOnce(new Error("Connection lost")).mockResolvedValueOnce({ retry_scheduled: true });
    const user = userEvent.setup();
    const approve = screen.getByRole("button", { name: "允许一次" });
    await user.click(approve);
    expect(await screen.findByRole("alert")).toHaveTextContent("决定未确认，可以重试。Connection lost");
    await waitFor(() => expect(approve).toBeEnabled());
    await user.click(approve);
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(approvalQueue).toHaveBeenCalledTimes(2);
    expect(decideApproval.mock.calls[1]).toEqual(decideApproval.mock.calls[0]);
  });

  it.each([{ run_id: "different-run" }, { approval_id: "different-approval" }, { proposal_id: "different-edit" },
    { workspace_id: "different-workspace" }])("does not navigate from a mismatched file preview %j", async (mismatch) => {
    const item = pending({ tool_name: "create_file", action_class: "workspace_write", proposal_id: "exact-edit",
      workspace_id: "original-workspace", allowed_actions: [], canonical_url: undefined, exact_target: undefined });
    const { onReviewFile, decideApproval } = renderCards(item, { effect: "file_review_required", ...mismatch });
    await screen.findByText("操作预览读取失败，请重新读取后确认批准范围。");
    expect(screen.queryByRole("button", { name: "审阅差异" })).not.toBeInTheDocument();
    expect(onReviewFile).not.toHaveBeenCalled(); expect(decideApproval).not.toHaveBeenCalled();
  });

  it.each([
    ["approve_once", "批准一次", "approved", "已批准这次网页请求。"],
    ["deny", "拒绝", "denied", "已拒绝这次网页请求。"],
  ] as const)("records a page-request %s without suggesting tool continuation", async (action, button, status, message) => {
    const item = pending({ tool_name: "agent_browser_sensitive", action_class: "browser_external_write", mode: "per_call",
      proposal_id: "browser-network-request-1", allowed_actions: ["approve_once", "deny"], canonical_url: undefined, exact_target: undefined });
    const hash = "91d28b1e660fca8e5a54e5f00e2756024be094bc718ce7fd660d1415f1a3922c8";
    const preview = { protocol_version: "approval_queue.v1", run_id: "run-1", approval_id: item.id,
      proposal_id: item.proposal_id, tool_name: item.tool_name, workspace_id: item.workspace_id,
      effect: "browser_sensitive_action", working_directory: "", fields: [
        { name: "operation", value: "POST" }, { name: "url", value: "http://127.0.0.1:51234/write" },
        { name: "body_bytes", value: "19" }, { name: "body_sha256", value: hash },
        { name: "expires_at", value: "2026-11-06T14:32:00Z" }], source_current: true, redacted: false, truncated: false };
    const decision = { version: "approval_control.v1", run_id: "run-1", approval_id: item.id, proposal_id: item.proposal_id,
      tool_name: item.tool_name, action, status, replayed: false, process_execution_enabled: false,
      shell_execution_enabled: false, docker_execution_enabled: false, workspace_write_applied: false,
      session_grant_created: false, capability_grant: false, execution_resumed: false, retry_completed: false, retry_scheduled: false };
    let decided = false;
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url);
      if (init?.method === "POST") decided = true;
      const queue = { protocol_version: "approval_queue.v1", run_id: "run-1", items: decided ? [] : [item],
        truncated: false, process_execution_enabled: false, session_grant_created: false, capability_grant: false };
      return new Response(JSON.stringify({ version: "api.v1", request_id: "browser-request-decision", data:
        path.endsWith("/decision") ? decision : path.endsWith("/preview") ? preview : queue }),
      { status: path.endsWith("/decision") ? 202 : 200, headers: { "Content-Type": "application/json" } });
    });
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("test-read", "/api/v1", "test-control");
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2ApprovalCards client={client} runID="run-1" threadID="thread-1" />
    </QueryClientProvider>);
    expect(await screen.findByText("网页请求")).toBeVisible();
    expect(screen.queryByText("agent_browser_sensitive")).not.toBeInTheDocument();
    expect(await screen.findByText("POST")).toBeVisible();
    expect(screen.getByText("http://127.0.0.1:51234/write")).toBeVisible();
    expect(screen.getByText("19")).toBeVisible();
    expect(screen.queryByText(hash)).not.toBeInTheDocument();
    expect(screen.queryByText("2026-11-06T14:32:00Z")).not.toBeInTheDocument();
    const user = userEvent.setup();
    await showDetails(user);
    expect(screen.getByText(hash)).toBeVisible();
    expect(screen.getByText("2026-11-06T14:32:00Z")).toBeVisible();
    await user.click(screen.getByRole("button", { name: button }));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByText(message)).not.toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.queryByText(/后续执行尚未完成|Agent 已继续处理/)).not.toBeInTheDocument();
    const posts = fetchMock.mock.calls.filter(([, init]) => init?.method === "POST");
    expect(posts).toHaveLength(1);
    expect(JSON.parse(String(posts[0][1]?.body))).toEqual({ version: "approval_control.v1", action });
  });

  it.each(["completed", "queued", "waiting_approval"])("clears a browser approval immediately on %s continuation", async (state) => {
    const item = pending({ tool_name: "agent_browser_sensitive", action_class: "browser_external_write", mode: "per_call",
      allowed_actions: ["approve_once", "deny"], canonical_url: undefined, exact_target: undefined });
    const preview = { protocol_version: "approval_queue.v1", run_id: "run-1", approval_id: item.id,
      proposal_id: item.proposal_id, tool_name: item.tool_name, workspace_id: item.workspace_id,
      effect: "browser_sensitive_action", working_directory: "", fields: [{ name: "summary", value: "Publish this draft once" }],
      source_current: true, redacted: false, truncated: false };
    const decision = { version: "approval_control.v1", run_id: "run-1", approval_id: item.id, proposal_id: item.proposal_id,
      tool_name: item.tool_name, action: "approve_once", status: "approved", replayed: false,
      process_execution_enabled: false, shell_execution_enabled: false, docker_execution_enabled: false,
      workspace_write_applied: false, session_grant_created: false, capability_grant: false,
      execution_resumed: false, retry_completed: false, retry_scheduled: false,
      continuation: { state, replayed: false, model_called: state !== "queued", tool_called: state !== "queued" } };
    const next = { ...item, id: "next-approval", proposal_id: "next-proposal" };
    const remaining = state === "waiting_approval" ? [next] : [];
    let decided = false;
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url);
      if (init?.method === "POST") decided = true;
      const queue = { protocol_version: "approval_queue.v1", run_id: "run-1", items: decided ? remaining : [item],
        truncated: false, process_execution_enabled: false, session_grant_created: false, capability_grant: false };
      const current = path.endsWith(`/${next.id}/preview`) ? { ...preview, approval_id: next.id, proposal_id: next.proposal_id,
        fields: [{ name: "summary", value: "Publish another draft" }] } : preview;
      return new Response(JSON.stringify({ version: "api.v1", request_id: "browser-decision", data:
        path.endsWith("/decision") ? decision : path.endsWith("/preview") ? current : queue }),
      { status: path.endsWith("/decision") ? 202 : 200, headers: { "Content-Type": "application/json" } });
    });
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("test-read", "/api/v1", "test-control");
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const { container } = render(<QueryClientProvider client={cache}>
      <V2ApprovalCards client={client} runID="run-1" threadID="thread-1" />
    </QueryClientProvider>);
    expect(await screen.findByText("Publish this draft once")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "批准一次" }));
    await waitFor(() => expect(screen.queryByText("Publish this draft once")).not.toBeInTheDocument());
    if (state === "waiting_approval") {
      expect(await screen.findByText("Publish another draft")).toBeVisible();
      expect(screen.getByRole("button", { name: "批准一次" })).toBeEnabled();
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
    } else {
      expect(container).toBeEmptyDOMElement();
    }
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === "POST")).toHaveLength(1);
  });
  it("renders a real create-file preview through the strict client and keeps approval in diff review", async () => {
    const item = pending({ id: "approval-20260910072057-6583f54ed917",
      proposal_id: "edit-99e4b9e0fc83e37efdda6745e8835851", workspace_id: "workspace-1",
      tool_name: "create_file", action_class: "workspace_write", allowed_actions: [],
      canonical_url: undefined, exact_target: undefined });
    const preview = { protocol_version: "approval_queue.v1", run_id: "run-1", approval_id: item.id,
      proposal_id: item.proposal_id, tool_name: "create_file", workspace_id: item.workspace_id,
      effect: "file_review_required", working_directory: ".", fields: [
        { name: "operation", value: "create" }, { name: "path", value: "package.json" }],
      source_current: true, redacted: false, truncated: false };
    const queue = { protocol_version: "approval_queue.v1", run_id: "run-1", items: [item],
      truncated: false, process_execution_enabled: false, session_grant_created: false, capability_grant: false };
    const fetchMock = vi.fn((url: string) => Promise.resolve(new Response(JSON.stringify({ version: "api.v1",
      request_id: "preview-create", data: String(url).endsWith("/preview") ? preview : queue }),
      { status: 200, headers: { "Content-Type": "application/json" } })));
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("test-read", "/api/v1", "test-control");
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ApprovalCards client={client} runID="run-1" threadID="thread-1" />
    </QueryClientProvider>);
    expect(await screen.findByText("package.json")).toBeInTheDocument();
    expect(screen.getByText("创建文件")).toBeVisible();
    expect(screen.getByText(/在任务的「审阅改动」中查看差异并批准/)).toBeVisible();
    expect(screen.queryByText("create")).not.toBeInTheDocument();
    expect(screen.queryByText("操作预览读取失败，请重新读取后确认批准范围。")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "批准一次" })).not.toBeInTheDocument();
    expect(fetchMock.mock.calls.every(([url]) => String(url).includes("/runs/run-1/approvals"))).toBe(true);
  });

  it("offers one-time, conversation, and deny choices for a new public HTTPS host", async () => {
    const user = userEvent.setup();
    const { decideApproval } = renderCards(pending());

    expect(await screen.findByRole("heading", { name: "允许读取 arxiv.org 吗？" })).toBeVisible();
    expect(await screen.findByText("https://arxiv.org/abs/2608.13637")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "允许一次" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "拒绝" })).toBeEnabled();

    await user.click(screen.getByRole("button", { name: /本对话允许.*arxiv\.org/ }));
    await waitFor(() => expect(decideApproval).toHaveBeenCalledWith(
      "run-1", "approval-web-fetch-1", {
        version: "approval_control.v1", action: "approve_for_thread",
      }, expect.stringMatching(/^v2-approval-/u),
    ));
  });

  it("does not offer a conversation-wide grant for ordinary approvals", async () => {
    const { approvalQueue } = renderCards(pending({
      action_class: "shell", allowed_actions: ["approve_once", "deny"],
      canonical_url: undefined, exact_target: undefined, tool_name: "shell",
    }));

    expect(await screen.findByText("批准这次模拟执行？")).toBeInTheDocument();
    expect(screen.getByText("echo inspection-only")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "批准模拟一次" })).toBeEnabled();
    await userEvent.click(screen.getByRole("button", { name: "审批选项" }));
    expect(screen.getAllByRole("menuitem")).toHaveLength(1);
    expect(screen.getByRole("menuitem", { name: "请求详情" })).toBeEnabled();
    await userEvent.keyboard("{Escape}");
    approvalQueue.mockResolvedValue({ items: [] });
    await userEvent.click(screen.getByRole("button", { name: "批准模拟一次" }));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("blocks stale previews while keeping denial available", async () => {
    const { decideApproval } = renderCards(pending(), { source_current: false });
    expect(await screen.findByText("操作已变化或审批已处理，请刷新最新状态。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "允许一次" })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "审批选项" }));
    expect(screen.getByRole("button", { name: /本对话允许.*arxiv\.org/ })).toBeDisabled();
    expect(screen.getByRole("menuitem", { name: "请求详情" })).toBeEnabled();
    await userEvent.setup().click(screen.getByRole("button", { name: "拒绝" }));
    await waitFor(() => expect(decideApproval).toHaveBeenCalledWith("run-1", pending().id,
      { version: "approval_control.v1", action: "deny" }, expect.any(String)));
  });

  it("requires a matching proposal preview and offers retry after a loading error", async () => {
    const { approvalPreview } = renderCards(pending(), { proposal_id: "another-proposal" });
    expect(await screen.findByText("操作预览读取失败，请重新读取后确认批准范围。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "允许一次" })).toBeDisabled();
    await userEvent.setup().click(screen.getByRole("button", { name: "重试操作预览" }));
    await waitFor(() => expect(approvalPreview).toHaveBeenCalledTimes(2));
  });

  it("clears scheduled reads without leaving a receipt or resurrecting a stale approval on refresh", async () => {
    const { decideApproval, approvalQueue, queryClient } = renderCards(pending());
    decideApproval.mockResolvedValueOnce({ retry_scheduled: true });
    await screen.findByText(pending().canonical_url!);
    await userEvent.click(screen.getByRole("button", { name: "允许一次" }));
    await waitFor(() => expect(approvalQueue).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    const queueKey = v2QueryKeys.approvals("run-1");
    await waitFor(() => expect(queryClient.isFetching({ queryKey: queueKey })).toBe(0));
    const queue = queryClient.getQueryData<ApprovalQueueView>(queueKey)!;
    expect(queue.items).toEqual([]);
    act(() => { queryClient.setQueryData(queueKey, { ...queue, items: [{ ...pending(), version: pending().version + 1 }] }); });
    expect(await screen.findByRole("article")).toBeVisible();
    expect(screen.queryByText("已允许本次读取 arxiv.org")).not.toBeInTheDocument();
  });

  it("replays a persisted web decision without offering a different choice", async () => {
    const user = userEvent.setup();
    const recovered = { ...pending(), allowed_actions: ["approve_for_thread"],
      status: "approved" } as unknown as ApprovalQueueItemView;
    const { decideApproval } = renderCards(recovered);
    decideApproval.mockResolvedValueOnce({ retry_scheduled: true });

    expect(await screen.findByText("网页读取中断")).toBeInTheDocument();
    expect(screen.getByText("本对话已允许读取此站点。")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "拒绝" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "允许一次" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "继续任务" }));
    await waitFor(() => expect(decideApproval).toHaveBeenCalledWith(
      "run-1", "approval-web-fetch-1", {
        version: "approval_control.v1", action: "approve_for_thread",
      }, expect.stringMatching(/^v2-approval-/u),
    ));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
});

function render(ui: ReactElement, options?: RenderOptions) {
 window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
 const Wrapper=options?.wrapper;
 return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
