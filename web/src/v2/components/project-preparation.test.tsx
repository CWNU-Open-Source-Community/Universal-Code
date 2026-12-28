import { act, fireEvent, render, screen, within, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { APIRequestError, type APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { preparationOperation, preparationView } from "../../test/project-preparation";
import { ProjectPreparation, ProjectPreparationPanel } from "./project-preparation";
import { V2RecoveryProvider } from "../recovery-storage";

function setup() {
  const client = { baseURL: "/api/v1", hasControl: true, hasRunExecution: true,
    getProjectPreparation: vi.fn().mockImplementation((runID: string, target: string) => Promise.resolve(preparationView({ run_id: runID, target }))),
    prepareProject: vi.fn().mockResolvedValue(preparationView({ latest: preparationOperation() })),
    getProjectPreparationOperation: vi.fn().mockImplementation((runID: string) => Promise.resolve(preparationOperation({ run_id: runID }))),
    cancelProjectPreparation: vi.fn().mockResolvedValue(preparationOperation({ state: "cancelled" })),
  };
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const ui = (runID = "run-1", working = false) => <LocaleProvider><QueryClientProvider client={queries}>
    <V2RecoveryProvider client={client} scopeID="preparation-db">
      <ProjectPreparation client={client as unknown as APIClient} runID={runID} threadID="thread-1" working={working} />
    </V2RecoveryProvider>
  </QueryClientProvider></LocaleProvider>;
  return { client, queries, ui };
}
beforeEach(() => localStorage.clear());

function receiptKey(baseURL: string, legacy = false) {
  const key = legacy ? "run:run-1:project-preparation" : "run:run-1:project-preparation-serialized";
  return `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent(baseURL)}:preparation-db:${encodeURIComponent(key)}`;
}

it("explains shared pnpm installation scope while keeping tests and consent on the selected package", async () => {
  const { client, ui } = setup();
  const initial = preparationView();
  client.getProjectPreparation.mockImplementation((runID: string, target: string) => Promise.resolve(preparationView({ run_id: runID, target,
    backend: "docker_standard_code", plan: { ...initial.plan, ecosystem: "pnpm", toolchain: "pnpm", workspace_root: ".",
      install_command: "pnpm install --offline --frozen-lockfile --ignore-scripts", test_command: "pnpm test" } })));
  render(ui());
  fireEvent.change(await screen.findByRole("textbox", { name: /项目目录/ }), { target: { value: "apps/web" } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await screen.findByText(/将准备整个工作区的依赖/);
  expect(screen.getByText("apps/web", { selector: "code" })).toBeInTheDocument();
  expect(await screen.findByText("pnpm test")).toBeVisible();
  fireEvent.click(screen.getByRole("checkbox", { name: "运行依赖的安装脚本（在Docker中）" }));
  expect(screen.getByText(/pnpm --recursive rebuild --pending/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledWith("run-1", expect.objectContaining({ target: "apps/web", run_install_scripts: true }), expect.any(String)));
});

it("canonicalizes newly selected package sources before persisting and submitting consent", async () => {
  const { client, ui } = setup();
  const sources = ["https://proxy.golang.org", "https://storage.googleapis.com"];
  const baseline = preparationView();
  client.getProjectPreparation.mockResolvedValue({ ...baseline, plan: { ...baseline.plan, ecosystem: "go", sources } });
  render(ui());
  fireEvent.click(await screen.findByRole("checkbox", { name: "允许下载：https://storage.googleapis.com" }));
  fireEvent.click(screen.getByRole("checkbox", { name: "允许下载：https://proxy.golang.org" }));
  fireEvent.click(screen.getByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledTimes(1));
  expect(client.prepareProject.mock.calls[0][1].allowed_sources).toEqual(sources);
  const stored = Object.keys(localStorage).find((key) => key.includes("project-preparation"));
  expect(JSON.parse(localStorage.getItem(stored!)!).value.body.allowed_sources).toEqual(sources);
});

it("replays recovered consent with its original source ordering", async () => {
  const { client, ui } = setup();
  const original = { version: "project-preparation.v1", target: ".", expected_fingerprint: "a".repeat(64),
    allowed_sources: ["https://storage.googleapis.com", "https://proxy.golang.org"],
    confirm_execution: true, run_install_scripts: false };
  const storageKey = receiptKey(client.baseURL, true);
  localStorage.setItem(storageKey, JSON.stringify({ version: "v2_recovery.v1", value: {
    runID: "run-1", key: "project-preparation-original", body: original,
  } }));
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "确认上次准备" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledWith("run-1", original, "project-preparation-original"));
});

it("shows detected commands and submits only the selected package sources and installation script consent", async () => {
  const { client, ui } = setup();
  render(ui());
  const prepare = await screen.findByRole("button", { name: "准备项目" });
  expect(screen.getByText("npm ci --offline --ignore-scripts=true")).toBeVisible();
  expect(screen.queryByText("npm test")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  expect(await screen.findByText("npm test")).toBeVisible();
  expect(document.querySelector(".v2-preparation-meta")).toHaveTextContent("Node.js 24 / npm");
  const download = screen.getByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" });
  const scripts = screen.getByRole("checkbox", { name: "运行依赖的安装脚本（在本地沙箱中）" });
  expect(download).not.toBeChecked();
  expect(scripts).not.toBeChecked();
  fireEvent.click(download);
  fireEvent.click(scripts);
  expect(screen.getByText("npm ci --offline --ignore-scripts=true npm rebuild --offline")).toBeInTheDocument();
  fireEvent.click(prepare);
  await screen.findByText("项目已准备");
  expect(client.prepareProject).toHaveBeenCalledWith("run-1", {
    version: "project-preparation.v1", target: ".", expected_fingerprint: "a".repeat(64),
    allowed_sources: ["https://registry.npmjs.org"], run_install_scripts: true, confirm_execution: true,
  }, expect.stringMatching(/^project-preparation-/));
  expect(screen.getByLabelText("依赖获取进度")).toHaveAttribute("value", "2");
  expect(client.getProjectPreparationOperation).toHaveBeenCalledWith("run-1", "prep-1", expect.any(AbortSignal));
});

it("keeps downloads off for cache-only preparation and allows detection on read-only connections", async () => {
  const { client, ui } = setup();
  const { rerender } = render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledTimes(1));
  expect(client.prepareProject.mock.calls[0][1]).toMatchObject({ allowed_sources: [], run_install_scripts: false });
  await screen.findByText("项目已准备");
  client.hasControl = false;
  rerender(ui());
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "检测目录" })).toBeEnabled();
});

it("preserves the original request across an unknown outcome and a changed detection result", async () => {
  const { client, ui, queries } = setup();
  client.prepareProject.mockRejectedValueOnce(new TypeError("connection lost"));
  render(ui());
  fireEvent.click(await screen.findByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" }));
  fireEvent.click(screen.getByRole("button", { name: "准备项目" }));
  await screen.findByRole("button", { name: "确认上次准备" });
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "项目目录" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "刷新检测" })).toBeEnabled();
  expect(client.prepareProject).toHaveBeenCalledTimes(1);
  const original = client.prepareProject.mock.calls[0];
  client.getProjectPreparation.mockResolvedValue(preparationView({ plan: { ...preparationView().plan, fingerprint: "d".repeat(64) } }));
  const before = client.getProjectPreparation.mock.calls.length;
  fireEvent.click(screen.getByRole("button", { name: "刷新检测" }));
  await waitFor(() => expect(client.getProjectPreparation.mock.calls.length).toBeGreaterThan(before));
  await waitFor(() => expect(queries.getQueryData(["run", "run-1", "project-preparation", client.baseURL, "."])).toMatchObject({
    plan: { fingerprint: "d".repeat(64) },
  }));
  await waitFor(() => expect(screen.getByRole("button", { name: "刷新检测" })).toBeEnabled());
  expect(screen.queryByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "确认上次准备" }));
  await screen.findByText("项目已准备");
  expect(client.prepareProject).toHaveBeenLastCalledWith(...original);
});

it("restores an unresolved request after reopening and reconciles it even when detection cannot be read", async () => {
  const { client, queries, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new TypeError("response lost"));
  const first = render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await screen.findByRole("button", { name: "确认上次准备" });
  const original = client.prepareProject.mock.calls[0];
  first.unmount();
  queries.clear();
  client.getProjectPreparation.mockRejectedValue(new TypeError("detection unavailable"));
  render(ui());
  await screen.findByText("detection unavailable");
  expect(client.prepareProject).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "确认上次准备" }));
  await screen.findByText("项目已准备");
  expect(client.prepareProject).toHaveBeenLastCalledWith(...original);
});

it("can check the saved request after refreshing a cached plan for a renamed directory without reloading", async () => {
  const { client, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new TypeError("first reply lost"))
    .mockRejectedValueOnce(new APIRequestError("old target invalid", "INVALID_ARGUMENT", 400));
  const page = render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await screen.findByText("first reply lost");
  client.getProjectPreparation.mockRejectedValue(new APIRequestError("old directory gone", "INVALID_ARGUMENT", 400));
  fireEvent.click(screen.getByRole("button", { name: "刷新检测" }));
  await screen.findByText("old directory gone");
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  client.hasControl = false;
  page.rerender(ui());
  expect(screen.getByRole("button", { name: "确认上次准备" })).toBeDisabled();
  client.hasControl = true;
  page.rerender(ui());
  const check = screen.getByRole("button", { name: "确认上次准备" });
  expect(check).toBeEnabled();
  fireEvent.click(check);
  fireEvent.click(await screen.findByRole("button", { name: "结束本地核对并重新检测" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "检测目录" })).toBeEnabled());
  expect(client.prepareProject).toHaveBeenCalledTimes(2);
  expect(client.prepareProject.mock.calls[0]).toEqual(client.prepareProject.mock.calls[1]);
  expect(client.cancelProjectPreparation).not.toHaveBeenCalled();
});

it("cancels the displayed operation and makes a new request only after a terminal failure", async () => {
  const { client, ui } = setup();
  const running = preparationOperation({ state: "downloading", completed_packages: 1, can_cancel: true, job: undefined });
  client.prepareProject.mockResolvedValueOnce(preparationView({ latest: running }));
  client.getProjectPreparationOperation.mockResolvedValue(running);
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  const cancel = await screen.findByRole("button", { name: "取消准备" });
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  const failed = preparationOperation({ state: "failed", error: "依赖校验失败，请刷新锁文件。", job: {
    ...preparationOperation().job!, state: "failed", exit_code: 1, stderr: "integrity mismatch",
  } });
  client.getProjectPreparationOperation.mockResolvedValue(failed);
  client.cancelProjectPreparation.mockResolvedValue(failed);
  fireEvent.click(cancel);
  await screen.findByText("integrity mismatch");
  expect(screen.getByText("依赖校验失败，请刷新锁文件。")).toBeInTheDocument();
  expect(client.cancelProjectPreparation).toHaveBeenCalledWith("run-1", "prep-1", expect.stringMatching(/^project-preparation-cancel-/));
  const originalKey = client.prepareProject.mock.calls[0][2];
  fireEvent.click(screen.getByRole("button", { name: "重新准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledTimes(2));
  expect(client.prepareProject.mock.calls[1][2]).not.toBe(originalKey);
});

it("allows correcting a rejected target and prevents preparation while the agent is working", async () => {
  const { client, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new APIRequestError("锁文件已更改，请重新检测。", "CONFLICT", 409));
  const { rerender } = render(ui());
  await screen.findByRole("button", { name: "准备项目" });
  fireEvent.change(screen.getByRole("textbox", { name: /项目目录/ }), { target: { value: "./web/" } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledWith("run-1", "web", expect.any(AbortSignal)));
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await screen.findByText("锁文件已更改，请重新检测。");
  await waitFor(() => expect(screen.getByRole("button", { name: "准备项目" })).toBeEnabled());
  expect(screen.queryByRole("button", { name: "确认上次准备" })).not.toBeInTheDocument();
  rerender(ui("run-1", true));
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
});

it("keeps significant spaces in the inspected and prepared directory", async () => {
  const { client, ui } = setup();
  render(ui());
  await screen.findByRole("button", { name: "准备项目" });
  const target = " web ";
  fireEvent.change(screen.getByRole("textbox", { name: /项目目录/ }), { target: { value: target } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledWith("run-1", target, expect.any(AbortSignal)));
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledWith("run-1",
    expect.objectContaining({ target }), expect.any(String)));
});

it("keeps a late response bound to the original Run when the selected Run changes", async () => {
  const { client, ui } = setup();
  let finish!: (value: ReturnType<typeof preparationView>) => void;
  client.prepareProject.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  const { rerender } = render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledTimes(1));
  rerender(ui("run-2"));
  await screen.findByRole("button", { name: "准备项目" });
  await act(async () => finish(preparationView({ latest: preparationOperation() })));
  expect(client.getProjectPreparationOperation.mock.calls.every(([runID]) => runID === "run-1")).toBe(true);
  expect(screen.queryByText("项目已准备")).not.toBeInTheDocument();
});

it("keeps a completed preparation attached to its directory when another directory is inspected", async () => {
  const { client, ui } = setup();
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await screen.findByText("项目已准备");
  fireEvent.change(screen.getByRole("textbox", { name: /项目目录/ }), { target: { value: "web" } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledWith("run-1", "web", expect.any(AbortSignal)));
  await screen.findByRole("button", { name: "准备项目" });
  expect(screen.queryByRole("region", { name: "项目准备进度" })).not.toBeInTheDocument();
});

it("displays actionable detection failures without offering an unavailable preparation", () => {
  const onPrepare = vi.fn();
  const view = preparationView({ available: false, plan: { ...preparationView().plan, ready: false,
    issues: ["缺少 package-lock.json，请先生成锁文件。"] } });
  render(<LocaleProvider><ProjectPreparationPanel view={view} onPrepare={onPrepare}
    onCancel={vi.fn()} onReadOperation={vi.fn()} /></LocaleProvider>);
  expect(screen.getByText("缺少 package-lock.json，请先生成锁文件。")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(screen.queryByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" })).not.toBeInTheDocument();
});

it("isolates a pending submission and its receipt from a legacy window's late refusal and success", async () => {
  const { client, ui } = setup();
  let finish!: (view: ReturnType<typeof preparationView>) => void;
  client.prepareProject.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  const page = render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.prepareProject).toHaveBeenCalledTimes(1));
  const [runID, body, key] = client.prepareProject.mock.calls[0];
  const legacyKey = receiptKey(client.baseURL, true);
  function legacyWrite(value: unknown) {
    const newValue = JSON.stringify({ version: "v2_recovery.v1", value });
    localStorage.setItem(legacyKey, newValue);
    window.dispatchEvent(new StorageEvent("storage", { key: legacyKey, storageArea: localStorage, newValue }));
  }
  act(() => legacyWrite(null));
  await act(async () => finish(preparationView({ latest: preparationOperation() })));
  await screen.findByText("项目已准备");
  act(() => legacyWrite({ runID, body, key: "project-preparation-older", operationID: "prep-older" }));
  expect(JSON.parse(localStorage.getItem(receiptKey(client.baseURL))!).value).toMatchObject({ key, body, operationID: "prep-1" });
  page.unmount();
  const reopened = setup();
  render(reopened.ui());
  await waitFor(() => expect(reopened.client.getProjectPreparationOperation).toHaveBeenCalledWith(runID, "prep-1", expect.any(AbortSignal)));
  expect(reopened.client.prepareProject).not.toHaveBeenCalled();
});

it("imports a saved legacy receipt once and does not restore it after a new submission is refused", async () => {
  const { client, ui } = setup();
  saveActiveReceipt(client.baseURL);
  const legacyKey = receiptKey(client.baseURL, true);
  const legacy = localStorage.getItem(legacyKey);
  client.getProjectPreparationOperation.mockResolvedValue(preparationOperation({ id: "prep-active", target: "web" }));
  client.prepareProject.mockRejectedValueOnce(new APIRequestError("denied", "POLICY_DENIED", 403));
  const page = render(ui());
  await screen.findByText("项目已准备");
  await waitFor(() => expect(localStorage.getItem(receiptKey(client.baseURL))).toBe(legacy));
  fireEvent.click(screen.getByRole("button", { name: "准备项目" }));
  await screen.findByText("denied");
  expect(localStorage.getItem(legacyKey)).toBe(legacy);
  expect(JSON.parse(localStorage.getItem(receiptKey(client.baseURL))!).value).toBeNull();
  page.unmount();
  const reopened = setup();
  render(reopened.ui());
  await screen.findByRole("button", { name: "准备项目" });
  expect(reopened.client.getProjectPreparationOperation).not.toHaveBeenCalled();
});

it("retains a second window's confirmed preparation when an earlier request fails late", async () => {
  const first = setup();
  let reject!: (reason: Error) => void;
  first.client.prepareProject.mockImplementationOnce(() => new Promise((_, nope) => { reject = nope; }));
  const a = render(first.ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(first.client.prepareProject).toHaveBeenCalledTimes(1));
  const key = first.client.prepareProject.mock.calls[0][2];
  // An independently mounted view opens while the first window's response is still outstanding.
  const second = setup();
  const b = render(second.ui());
  const original = await within(b.container).findByRole("button", { name: "确认上次准备" });
  fireEvent.click(original);
  await waitFor(() => expect(second.client.prepareProject).toHaveBeenCalledWith("run-1", expect.anything(), key));
  const storageKey = receiptKey(first.client.baseURL);
  await waitFor(() => expect(localStorage.getItem(storageKey)).toContain("prep-1"));
  await act(async () => reject(new APIRequestError("permission changed", "permission_denied", 403)));
  // Late rejection is about the original POST, not the more recent receipt.
  expect(JSON.parse(localStorage.getItem(storageKey)!).value?.operationID).toBe("prep-1");
  a.unmount(); b.unmount();
});


it("can confirm the initial submission after a later reconciliation is rejected", async () => {
  const first = setup();
  let finish!: (view: ReturnType<typeof preparationView>) => void;
  first.client.prepareProject.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  const a = render(first.ui());
  fireEvent.click(await within(a.container).findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(first.client.prepareProject).toHaveBeenCalledTimes(1));
  const second = setup();
  second.client.prepareProject.mockRejectedValueOnce(new APIRequestError("permission changed", "permission_denied", 403));
  const b = render(second.ui());
  fireEvent.click(await within(b.container).findByRole("button", { name: "确认上次准备" }));
  await waitFor(() => expect(second.client.prepareProject).toHaveBeenCalledTimes(1));
  const storageKey = receiptKey(first.client.baseURL);
  await within(b.container).findByRole("alert");
  expect(JSON.parse(localStorage.getItem(storageKey)!).value.key).toBe(first.client.prepareProject.mock.calls[0][2]);
  await act(async () => finish(preparationView({ latest: preparationOperation() })));
  await waitFor(() => expect(JSON.parse(localStorage.getItem(storageKey)!).value.operationID).toBe("prep-1"));
});


it("can re-inspect after both windows definitively reject original consent for a changed lockfile", async () => {
  const a = setup();
  let reject!: (reason: Error) => void;
  a.client.prepareProject.mockImplementationOnce(() => new Promise((_, nope) => {reject=nope;}));
  const one = render(a.ui());
  fireEvent.click(await within(one.container).findByRole("button",{name:"准备项目"}));
  await waitFor(()=>expect(a.client.prepareProject).toHaveBeenCalledTimes(1));
  const stale = new APIRequestError("项目文件已变化，请重新检测并确认依赖源", "PROJECT_PREPARATION_PLAN_CHANGED",409);
  const b=setup(); b.client.prepareProject.mockRejectedValue(stale);
  const two = render(b.ui());
  fireEvent.click(await within(two.container).findByRole("button",{name:"确认上次准备"}));
  await within(two.container).findByRole("alert");
  await act(async()=>reject(stale));
  await within(one.container).findByRole("alert");
  one.unmount();two.unmount();
  const c=setup();c.client.prepareProject.mockRejectedValue(stale);
  const reopened=render(c.ui());
  const inspect=await within(reopened.container).findByRole("button",{name:"检测目录"});
  await waitFor(()=>expect(inspect).toBeEnabled(),{timeout:600});
});

it.each([
  [409, "PROJECT_PREPARATION_PLAN_CHANGED"], [412, "FAILED_PRECONDITION"], [400, "INVALID_ARGUMENT"],
] as const)("can explicitly leave an unknown request after its stale plan is refused (%s), without cancelling or resubmitting", async (status, code) => {
  const first = setup();
  first.client.prepareProject.mockRejectedValue(new TypeError("connection lost"));
  const a = render(first.ui());
  fireEvent.click(await within(a.container).findByRole("button", { name: "准备项目" }));
  await within(a.container).findByRole("alert");
  a.unmount();
  const second = setup();
  second.client.prepareProject.mockRejectedValueOnce(new APIRequestError("not authorized", "POLICY_DENIED", 403))
    .mockRejectedValue(new APIRequestError("old plan", code, status));
  const b = render(second.ui());
  fireEvent.click(await within(b.container).findByRole("button", { name: "确认上次准备" }));
  await within(b.container).findByText("not authorized");
  expect(within(b.container).queryByRole("button", { name: "结束本地核对并重新检测" })).not.toBeInTheDocument();
  fireEvent.click(within(b.container).getByRole("button", { name: "确认上次准备" }));
  const release = await within(b.container).findByRole("button", { name: "结束本地核对并重新检测" });
  fireEvent.click(release);
  await waitFor(() => expect(within(b.container).getByRole("button", { name: "检测目录" })).toBeEnabled());
  expect(second.client.prepareProject).toHaveBeenCalledTimes(2);
  expect(second.client.cancelProjectPreparation).not.toHaveBeenCalled();
  expect(new Set([...first.client.prepareProject.mock.calls, ...second.client.prepareProject.mock.calls].map((args) => args[2])).size).toBe(1);
});


it("allows ending an uncertain check only for the old service's exact stale-plan conflict", async () => {
  const { client, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new TypeError("response lost"))
    .mockRejectedValueOnce(new APIRequestError("preparation request key belongs to a different intent", "CONFLICT", 409))
    .mockRejectedValueOnce(new APIRequestError("项目文件已变化，请重新检测并确认依赖源", "CONFLICT", 409));
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  fireEvent.click(await screen.findByRole("button", { name: "确认上次准备" }));
  await screen.findByText("preparation request key belongs to a different intent");
  expect(screen.queryByRole("button", { name: "结束本地核对并重新检测" })).not.toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "项目目录" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "确认上次准备" }));
  fireEvent.click(await screen.findByRole("button", { name: "结束本地核对并重新检测" }));
  await waitFor(() => expect(screen.getByRole("textbox", { name: "项目目录" })).toBeEnabled());
  const original = client.prepareProject.mock.calls[0];
  expect(client.prepareProject.mock.calls).toEqual([original, original, original]);
  expect(screen.getByLabelText("已结束的本地核对")).toHaveTextContent(original[2]);
  expect(client.cancelProjectPreparation).not.toHaveBeenCalled();
});

it("can re-inspect when both concurrent submissions get independent permission denials", async () => {
  const a = setup();
  let reject!: (reason: Error) => void;
  a.client.prepareProject.mockImplementationOnce(() => new Promise((_, nope) => {reject=nope;}));
  const one = render(a.ui());
  fireEvent.click(await within(one.container).findByRole("button",{name:"准备项目"}));
  await waitFor(()=>expect(a.client.prepareProject).toHaveBeenCalledTimes(1));
  const stale = new APIRequestError("permission denied", "POLICY_DENIED",403);
  const b=setup(); b.client.prepareProject.mockRejectedValue(stale);
  const two = render(b.ui());
  fireEvent.click(await within(two.container).findByRole("button",{name:"确认上次准备"}));
  await within(two.container).findByRole("alert");
  await act(async()=>reject(stale));
  await within(one.container).findByRole("alert");
  one.unmount();two.unmount();
  const c=setup();c.client.prepareProject.mockRejectedValue(stale);
  const reopened=render(c.ui());
  const inspect=await within(reopened.container).findByRole("button",{name:"检测目录"});
  await waitFor(()=>expect(inspect).toBeEnabled(),{timeout:600});
});

it.each([
  ["success", false], ["refusal", false], ["network loss", false],
  ["success", true], ["refusal", true], ["network loss", true],
] as const)("retains the old %s in ended checks across reload (new request: %s)", async (outcome, startNew) => {
  const first = setup();
  let finish!: (view: ReturnType<typeof preparationView>) => void;
  let fail!: (error: Error) => void;
  first.client.prepareProject.mockImplementationOnce(() => new Promise((resolve, reject) => { finish = resolve; fail = reject; }));
  const a = render(first.ui());
  fireEvent.click(await within(a.container).findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(first.client.prepareProject).toHaveBeenCalledTimes(1));
  const original = first.client.prepareProject.mock.calls[0][2];
  const second = setup();
  second.client.prepareProject.mockRejectedValueOnce(new APIRequestError("unavailable", "FAILED_PRECONDITION", 412))
    .mockResolvedValueOnce(preparationView({ target: "web", latest: preparationOperation({ id: "prep-new", target: "web" }) }));
  const b = render(second.ui());
  const controls = within(b.container);
  fireEvent.click(await controls.findByRole("button", { name: "确认上次准备" }));
  fireEvent.click(await controls.findByRole("button", { name: "结束本地核对并重新检测" }));
  await waitFor(() => expect(controls.getByRole("button", { name: "检测目录" })).toBeEnabled());
  if (startNew) {
    fireEvent.change(controls.getByRole("textbox", { name: /项目目录/ }), { target: { value: "web" } });
    fireEvent.click(controls.getByRole("button", { name: "检测目录" }));
    await waitFor(() => expect(second.client.getProjectPreparation).toHaveBeenCalledWith("run-1", "web", expect.anything()));
    fireEvent.click(await controls.findByRole("button", { name: "准备项目" }));
  }
  const currentKey = receiptKey(first.client.baseURL);
  if (startNew) await waitFor(() => expect(JSON.parse(localStorage.getItem(currentKey)!).value.operationID).toBe("prep-new"));
  await act(async () => {
    if (outcome === "success") finish(preparationView({ latest: preparationOperation({ id: "prep-original" }) }));
    else fail(outcome === "refusal" ? new APIRequestError("denied", "POLICY_DENIED", 403) : new TypeError("lost"));
  });
  a.unmount(); b.unmount();
  render(setup().ui());
  const history = await screen.findByLabelText("已结束的本地核对");
  expect(history).toHaveTextContent(original);
  expect(history).toHaveTextContent(outcome === "success" ? "prep-original" :
    outcome === "refusal" ? "提交均已被拒绝" : "结果仍未确认");
  if (startNew) expect(JSON.parse(localStorage.getItem(currentKey)!).value.operationID).toBe("prep-new");
  expect(first.client.prepareProject).toHaveBeenCalledTimes(1);
  expect(second.client.prepareProject).toHaveBeenCalledTimes(startNew ? 2 : 1);
  expect(second.client.cancelProjectPreparation).not.toHaveBeenCalled();
});

it("offers one inspection action unless the draft selects a different directory", async () => {
  const { client, ui } = setup();
  render(ui());
  const inspect = await screen.findByRole("button", { name: "检测目录" });
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  expect(screen.queryByRole("button", { name: /刷新/ })).not.toBeInTheDocument();
  await waitFor(() => expect(inspect).toBeEnabled());
  fireEvent.click(inspect);
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(inspect).toBeEnabled());
  for (const value of ["", "./", "."]) {
    fireEvent.change(directory, { target: { value } });
    expect(screen.queryByRole("button", { name: /刷新/ })).not.toBeInTheDocument();
  }
  fireEvent.change(directory, { target: { value: "web" } });
  fireEvent.click(screen.getByRole("button", { name: /刷新已检测目录：/ }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledTimes(3));
  expect(client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe(".");
  expect(directory).toHaveValue("web");
  await waitFor(() => expect(inspect).toBeEnabled());
  fireEvent.click(inspect);
  await waitFor(() => expect(client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe("web"));
  expect(screen.queryByRole("button", { name: /刷新/ })).not.toBeInTheDocument();
  expect(client.prepareProject).not.toHaveBeenCalled();
});

it("shows only meaningful download or script choices and keeps the unavailable reason", () => {
  const base = preparationView();
  const ui = (available: boolean, sources: string[], uncertain = false) => <LocaleProvider>
    <ProjectPreparationPanel view={{ ...base, available, backend: "", reason: available ? "" : "开始编码以准备所选沙箱",
      plan: { ...base.plan, sources } }} uncertain={uncertain}
      onPrepare={vi.fn()} onCancel={vi.fn()} onReadOperation={vi.fn()} />
  </LocaleProvider>;
  const panel = render(ui(false, []));
  expect(screen.queryByRole("group", { name: "本次准备的依赖下载" })).not.toBeInTheDocument();
  expect(screen.queryByRole("group", { name: "安装脚本授权" })).not.toBeInTheDocument();
  expect(screen.getByText("开始编码后可准备项目")).toBeVisible();
  panel.rerender(ui(true, []));
  expect(screen.getByRole("group", { name: "安装脚本授权" })).toBeVisible();
  expect(screen.getByRole("checkbox", { name: "运行依赖的安装脚本" })).toBeEnabled();
  expect(screen.getByRole("checkbox", { name: "运行依赖的安装脚本" })).not.toBeChecked();
  expect(screen.queryByText("下载授权仅适用于本次锁文件。")).not.toBeInTheDocument();
  panel.rerender(ui(true, [], true));
  expect(screen.queryByRole("group", { name: "安装脚本授权" })).not.toBeInTheDocument();
  panel.rerender(ui(false, ["https://registry.npmjs.org"]));
  expect(screen.queryByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" })).not.toBeInTheDocument();
  expect(screen.queryByText("下载授权仅适用于本次锁文件。")).not.toBeInTheDocument();
});

it("keeps the stale-plan error and its recovery actions in the same local group", async () => {
  const { client, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new TypeError("connection lost"))
    .mockRejectedValueOnce(new APIRequestError("项目文件已变化，请重新检测并确认依赖源", "PROJECT_PREPARATION_PLAN_CHANGED", 409));
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  fireEvent.click(await screen.findByRole("button", { name: "确认上次准备" }));
  const error = await screen.findByText("项目文件已变化，请重新检测并确认依赖源");
  const group = error.closest(".v2-preparation-recovery");
  expect(error).toHaveAttribute("role", "alert");
  expect(group).not.toBeNull();
  expect(within(group as HTMLElement).getByRole("button", { name: "确认上次准备" })).toBeVisible();
  expect(within(group as HTMLElement).getByRole("button", { name: "结束本地核对并重新检测" })).toBeVisible();
  expect(screen.getByRole("button", { name: "刷新检测" })).toBeEnabled();
});

it("binds a different window's unresolved request to its actual directory without replacing the local draft", async () => {
  const first = setup();
  const one = render(first.ui());
  const left = within(one.container);
  const draft = await left.findByRole("textbox", { name: "项目目录" });
  await waitFor(() => expect(left.getByRole("button", { name: "检测目录" })).toBeEnabled());
  fireEvent.change(draft, { target: { value: "local-draft" } });
  const second = setup();
  second.client.prepareProject.mockRejectedValueOnce(new TypeError("response lost"));
  const two = render(second.ui());
  const right = within(two.container);
  fireEvent.change(await right.findByRole("textbox", { name: "项目目录" }), { target: { value: "web" } });
  await waitFor(() => expect(right.getByRole("button", { name: "检测目录" })).toBeEnabled());
  fireEvent.click(right.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(second.client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe("web"));
  fireEvent.click(await right.findByRole("button", { name: "准备项目" }));
  await right.findByRole("button", { name: "确认上次准备" });
  const original = second.client.prepareProject.mock.calls[0];
  expect(original[1].target).toBe("web");
  const key = receiptKey(first.client.baseURL);
  await act(async () => window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage, newValue: localStorage.getItem(key) })));
  await waitFor(() => expect(draft).toHaveValue("web"));
  expect(draft).toBeDisabled();
  const refresh = left.getByRole("button", { name: "刷新检测" });
  await waitFor(() => expect(refresh).toBeEnabled());
  const calls = first.client.getProjectPreparation.mock.calls.length;
  fireEvent.click(refresh);
  await waitFor(() => expect(first.client.getProjectPreparation).toHaveBeenCalledTimes(calls + 1));
  expect(first.client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe("web");
  first.client.prepareProject.mockRejectedValueOnce(new APIRequestError("old plan", "PROJECT_PREPARATION_PLAN_CHANGED", 409));
  fireEvent.click(left.getByRole("button", { name: "确认上次准备" }));
  const release = await left.findByRole("button", { name: "结束本地核对并重新检测" });
  expect(first.client.prepareProject).toHaveBeenLastCalledWith(...original);
  fireEvent.click(release);
  await waitFor(() => expect(draft).toBeEnabled());
  expect(draft).toHaveValue("local-draft");
  expect(left.getByRole("button", { name: /刷新已检测目录：/ })).toHaveTextContent(".");
  expect(first.client.prepareProject).toHaveBeenCalledTimes(1);
});

it("keeps a confirmed foreign receipt visible through active progress and restores the local draft at its end", async () => {
  const first = setup();
  const one = render(first.ui());
  const a = within(one.container);
  const draft = await a.findByRole("textbox", { name: "项目目录" });
  await waitFor(() => expect(a.getByRole("button", { name: "检测目录" })).toBeEnabled());
  fireEvent.change(draft, { target: { value: "future-directory" } });
  const second = setup();
  second.client.prepareProject.mockRejectedValueOnce(new TypeError("response lost"));
  const two = render(second.ui());
  const b = within(two.container);
  fireEvent.change(await b.findByRole("textbox", { name: "项目目录" }), { target: { value: "web" } });
  await waitFor(() => expect(b.getByRole("button", { name: "检测目录" })).toBeEnabled());
  fireEvent.click(b.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(second.client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe("web"));
  fireEvent.click(await b.findByRole("button", { name: "准备项目" }));
  await b.findByRole("button", { name: "确认上次准备" });
  const key = receiptKey(first.client.baseURL);
  await act(async () => window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage, newValue: localStorage.getItem(key) })));
  const moving = preparationOperation({ target: "web", state: "downloading", can_cancel: true, job: undefined });
  first.client.prepareProject.mockResolvedValueOnce(preparationView({ target: "web", latest: moving }));
  first.client.getProjectPreparationOperation.mockResolvedValue(moving);
  first.client.getProjectPreparation.mockImplementation((runID: string, target: string) => Promise.resolve(preparationView({ run_id: runID, target })));
  fireEvent.click(await a.findByRole("button", { name: "确认上次准备" }));
  await a.findByRole("button", { name: "取消准备" });
  expect(draft).toHaveValue("web");
  expect(draft).toBeDisabled();
  expect(first.client.prepareProject).toHaveBeenLastCalledWith(...second.client.prepareProject.mock.calls[0]);
  first.client.getProjectPreparationOperation.mockResolvedValue(preparationOperation({ target: "web", state: "ready", can_cancel: false }));
  await act(async () => first.queries.invalidateQueries({ queryKey: ["run", "run-1", "project-preparation-operation"] }));
  await a.findByText("项目已准备", { exact: true });
  expect(a.queryByRole("button", { name: "取消准备" })).not.toBeInTheDocument();
  expect(draft).toHaveValue("future-directory");
  expect(draft).toBeEnabled();
  expect(a.getByRole("button", { name: /刷新已检测目录：/ })).toHaveTextContent("web");
  fireEvent.click(a.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(first.client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe("future-directory"));
  expect(a.queryByRole("region", { name: "项目准备进度" })).not.toBeInTheDocument();
});

function saveActiveReceipt(baseURL: string) {
  const body = { version: "project-preparation.v1", target: "web", expected_fingerprint: "a".repeat(64),
    allowed_sources: [], confirm_execution: true, run_install_scripts: false };
  const key = receiptKey(baseURL, true);
  localStorage.setItem(key, JSON.stringify({ version: "v2_recovery.v1", value: {
    runID: "run-1", key: "project-preparation-original", body, operationID: "prep-active",
  } }));
}

it.each([true, false])("retries a saved receipt without resubmitting preparation (plan available: %s)", async (hasPlan) => {
  const { client, ui } = setup();
  saveActiveReceipt(client.baseURL);
  if (!hasPlan) client.getProjectPreparation.mockRejectedValue(new TypeError("detection unavailable"));
  client.getProjectPreparationOperation.mockRejectedValueOnce(new TypeError("offline"))
    .mockResolvedValue(preparationOperation({ id: "prep-active", target: "web" }));
  render(ui());
  if (!hasPlan) await screen.findByText("detection unavailable");
  expect(await screen.findByText("无法读取准备进度。")).toBeVisible();
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  expect(directory).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "重试读取进度" }));
  await waitFor(() => expect(directory).toBeEnabled());
  expect(screen.queryByText("无法读取准备进度。")).not.toBeInTheDocument();
  expect(client.getProjectPreparationOperation).toHaveBeenCalledTimes(2);
  expect(client.getProjectPreparationOperation).toHaveBeenLastCalledWith("run-1", "prep-active", expect.any(AbortSignal));
  expect(client.prepareProject).not.toHaveBeenCalled();
});

it("does not expose a new preparation while the confirmed operation has not yet been read", async () => {
  const { client, ui } = setup();
  saveActiveReceipt(client.baseURL);
  let finish!: (value: ReturnType<typeof preparationOperation>) => void;
  client.getProjectPreparationOperation.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  render(ui());
  await screen.findByText("正在读取准备进度…");
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "项目目录" })).toBeDisabled();
  expect(screen.getByRole("textbox", { name: "项目目录" })).toHaveValue("web");
  const refresh = screen.getByRole("button", { name: "刷新检测" });
  expect(refresh).toBeEnabled();
  fireEvent.click(refresh);
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledTimes(2));
  expect(client.prepareProject).not.toHaveBeenCalled();
  await act(async () => finish(preparationOperation({ id: "prep-active", target: "web", state: "downloading", can_cancel: true, job: undefined })));
  expect(await screen.findByRole("button", { name: "取消准备" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
});

it("keeps ordinary unavailable plans minimal but exposes actual inspection results directly", async () => {
  const { client, ui } = setup();
  const base = preparationView();
  const view = { ...base, available: false, backend: "", reason: "开始编码以准备所选沙箱",
    plan: { ...base.plan, sources: [], package_count: 0 },
    cache: { status: "ready" as const, cached_packages: 0, total_packages: 0 } };
  client.getProjectPreparation.mockResolvedValue(view);
  render(ui());
  expect(await screen.findByText("开始编码后可准备项目")).toBeVisible();
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(screen.queryByText(base.plan.install_command)).not.toBeInTheDocument();
  expect(document.querySelector(".v2-preparation-inspection")).toBeNull();
  expect(document.querySelector(".v2-project-preparation details")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  expect(await screen.findByText(base.plan.install_command)).toBeVisible();
  expect(screen.getByText(base.plan.test_command)).toBeVisible();
  expect(screen.getByText("package-lock.json")).toBeVisible();
  expect(document.querySelector(".v2-preparation-meta")).toHaveTextContent("无需下载依赖");
  expect(client.getProjectPreparation).toHaveBeenCalledTimes(2);
  expect(client.prepareProject).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(document.querySelector(".v2-project-preparation details")).toBeNull();
});

it("rechecks a recently cached directory and hides inspection details until the new request succeeds", async () => {
  const { client, queries, ui } = setup();
  queries.setQueryDefaults(["run", "run-1", "project-preparation"], { staleTime: 5_000 });
  const base = preparationView();
  const blocked = { ...base, available: false, backend: "", reason: "开始编码以准备所选沙箱" };
  client.getProjectPreparation.mockImplementation((runID: string, target: string) => Promise.resolve({ ...blocked, run_id: runID, target }));
  render(ui());
  await screen.findByText("开始编码后可准备项目");
  let resolveWeb!: (view: ReturnType<typeof preparationView>) => void;
  queries.setQueryData(["run", "run-1", "project-preparation", client.baseURL, "web"], { ...blocked, target: "web" });
  client.getProjectPreparation.mockImplementationOnce(() => new Promise((resolve) => { resolveWeb = resolve; }));
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  fireEvent.change(directory, { target: { value: "web" } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(resolveWeb).toBeDefined());
  expect(document.querySelector(".v2-preparation-inspection")).toBeNull();
  await act(async () => resolveWeb({ ...blocked, target: "web", plan: { ...blocked.plan, install_command: "web command" } }));
  expect(await screen.findByText("web command")).toBeVisible();
  fireEvent.change(directory, { target: { value: "." } });
  expect(within(document.querySelector(".v2-preparation-inspection")!).getByText("已检测目录：", { exact: false })).toHaveTextContent("web");
  client.getProjectPreparation.mockRejectedValueOnce(new APIRequestError("检测失败", "FAILED_PRECONDITION", 412));
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await screen.findByText("检测失败");
  expect(client.getProjectPreparation.mock.calls.map(([, target]) => target)).toEqual([".", "web", "."]);
  expect(screen.queryByText("web command")).not.toBeInTheDocument();
  expect(document.querySelector(".v2-preparation-inspection")).toBeNull();
  expect(client.prepareProject).not.toHaveBeenCalled();
});

it("does not mistake an incomplete zero-package inspection for observed no-download readiness", () => {
  const base = preparationView();
  const view = { ...base, available: false, backend: "", reason: "缺少锁文件",
    plan: { ...base.plan, ready: false, issues: ["缺少锁文件"], sources: [], package_count: 0 },
    cache: { status: "empty" as const, cached_packages: 0, total_packages: 0 } };
  render(<LocaleProvider><ProjectPreparationPanel view={view} explicitInspection onPrepare={vi.fn()}
    onCancel={vi.fn()} onReadOperation={vi.fn()} /></LocaleProvider>);
  expect(screen.queryByText("无需下载依赖")).not.toBeInTheDocument();
  expect(screen.getAllByText("缺少锁文件")).toHaveLength(1);
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
});

it("shows actual installation commands next to live download permission without an accordion", () => {
  const base = preparationView();
  const onPrepare = vi.fn();
  const { container } = render(<LocaleProvider><ProjectPreparationPanel view={base} onPrepare={onPrepare}
    onCancel={vi.fn()} onReadOperation={vi.fn()} /></LocaleProvider>);
  const installation = screen.getByText(base.plan.install_command);
  expect(installation).toBeVisible();
  expect(screen.queryByText(base.plan.test_command)).not.toBeInTheDocument();
  expect(screen.getByText("下载授权仅适用于本次锁文件。")).toBeVisible();
  expect(screen.getByText("package-lock.json")).toBeVisible();
  const permission = screen.getByRole("group", { name: "本次准备的依赖下载" });
  expect(permission.compareDocumentPosition(installation) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  const source = screen.getByRole("checkbox", { name: "允许下载：https://registry.npmjs.org" });
  const scripts = screen.getByRole("checkbox", { name: "运行依赖的安装脚本（在本地沙箱中）" });
  fireEvent.click(source);
  scripts.focus();
  fireEvent.click(scripts);
  expect(scripts).toHaveFocus();
  expect(container.querySelector("details")).toBeNull();
  expect(screen.getByText("npm ci --offline --ignore-scripts=true npm rebuild --offline")).toBeVisible();
  expect(onPrepare).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "准备项目" }));
  expect(onPrepare).toHaveBeenCalledWith({ allowedSources: ["https://registry.npmjs.org"], runInstallScripts: true });
});

it("shows exact script commands directly when the only new choice is installation-script consent", () => {
  const base = preparationView();
  const view = { ...base, plan: { ...base.plan, package_count: 0, sources: [] },
    cache: { status: "ready" as const, cached_packages: 0, total_packages: 0 } };
  const { container } = render(<LocaleProvider><ProjectPreparationPanel view={view} onPrepare={vi.fn()}
    onCancel={vi.fn()} onReadOperation={vi.fn()} /></LocaleProvider>);
  const scripts = screen.getByRole("checkbox", { name: "运行依赖的安装脚本（在本地沙箱中）" });
  expect(scripts).toBeVisible();
  expect(screen.getByText(base.plan.install_command)).toBeVisible();
  fireEvent.click(scripts);
  expect(container.querySelector("details")).toBeNull();
  expect(screen.getByText("npm ci --offline --ignore-scripts=true npm rebuild --offline")).toBeVisible();
});

it("clears only stale directory validation when a valid draft refreshes the already inspected directory", async () => {
  const { client, ui } = setup();
  render(ui());
  const inspect = await screen.findByRole("button", { name: "检测目录" });
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  await waitFor(() => expect(inspect).toBeEnabled());
  const initial = client.getProjectPreparation.mock.calls.length;
  fireEvent.change(directory, { target: { value: "../outside" } });
  fireEvent.click(inspect);
  expect(screen.getByText("请输入项目内的相对目录。")).toBeVisible();
  expect(client.getProjectPreparation).toHaveBeenCalledTimes(initial);
  fireEvent.change(directory, { target: { value: "deps" } });
  expect(screen.queryByText("请输入项目内的相对目录。")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: /刷新已检测目录：/ }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledTimes(initial + 1));
  expect(client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe(".");
  expect(directory).toHaveValue("deps");
  expect(client.prepareProject).not.toHaveBeenCalled();
});

it("keeps the actual preparation refusal visible when correcting a separate invalid draft", async () => {
  const { client, ui } = setup();
  client.prepareProject.mockRejectedValueOnce(new APIRequestError("实际准备请求被拒绝", "POLICY_DENIED", 403));
  render(ui());
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await screen.findByText("实际准备请求被拒绝");
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  const inspect = await screen.findByRole("button", { name: "检测目录" });
  await waitFor(() => expect(inspect).toBeEnabled());
  const initial = client.getProjectPreparation.mock.calls.length;
  fireEvent.change(directory, { target: { value: "../outside" } });
  fireEvent.click(inspect);
  expect(screen.getByText("请输入项目内的相对目录。")).toBeVisible();
  expect(screen.getByText("实际准备请求被拒绝")).toBeVisible();
  expect(client.getProjectPreparation).toHaveBeenCalledTimes(initial);
  fireEvent.change(directory, { target: { value: "deps" } });
  fireEvent.click(screen.getByRole("button", { name: /刷新已检测目录：/ }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledTimes(initial + 1));
  expect(client.getProjectPreparation.mock.calls.at(-1)?.[1]).toBe(".");
  expect(directory).toHaveValue("deps");
  expect(screen.queryByText("请输入项目内的相对目录。")).not.toBeInTheDocument();
  expect(screen.getByText("实际准备请求被拒绝")).toBeVisible();
  expect(client.prepareProject).toHaveBeenCalledTimes(1);
});

it("emphasizes only the next action without changing availability of the inspected target", async () => {
  const { client, ui } = setup();
  client.getProjectPreparation.mockImplementation((runID: string, target: string) => Promise.resolve(preparationView({
    run_id: runID, target, available: target !== ".", reason: target === "." ? "开始编码以准备所选沙箱" : "",
  })));
  render(ui());
  const inspect = screen.getByRole("button", { name: "检测目录" });
  const directory = screen.getByRole("textbox", { name: "项目目录" });
  await screen.findByText("开始编码后可准备项目");
  expect(screen.queryByRole("button", { name: "准备项目" })).not.toBeInTheDocument();
  expect(inspect).toHaveClass("v2-preparation-primary");
  fireEvent.change(directory, { target: { value: "web" } });
  expect(inspect).toHaveClass("v2-preparation-primary");
  fireEvent.click(inspect);
  await waitFor(() => expect(screen.getByRole("button", { name: "准备项目" })).toBeEnabled());
  const prepare = screen.getByRole("button", { name: "准备项目" });
  expect(prepare).toHaveClass("v2-preparation-primary");
  expect(inspect).toHaveClass("v2-preparation-secondary");
  fireEvent.change(directory, { target: { value: "." } });
  expect(inspect).toHaveClass("v2-preparation-primary");
  expect(prepare).toBeEnabled();
  expect(prepare).toHaveClass("v2-preparation-secondary");
  expect(prepare.closest(".v2-preparation-footer")).toHaveTextContent("准备已检测目录：web");
  expect(screen.getByRole("button", { name: /刷新已检测目录：/ })).toHaveTextContent("web");
  expect(client.prepareProject).not.toHaveBeenCalled();
});
