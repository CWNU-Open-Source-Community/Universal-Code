import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { APIRequestError, type APIClient } from "../api/client";
import type { SandboxEnvironmentControlRequestView } from "../api/types";
import { sandboxEnvironmentFixture } from "../test/sandbox-environment";
import { SandboxEnvironmentPanel } from "./sandbox-environment-panel";

const desktop = vi.hoisted(() => ({ enabled: true, restart: vi.fn() }));
vi.mock("../lib/desktop-bridge", () => ({ desktopSandboxRestartEnabled: () => desktop.enabled,
  restartDesktopWithSandboxSettings: desktop.restart, desktopErrorMessage: (error: Error) => error.message }));
vi.mock("../lib/locale", () => ({ useLocale: () => ({ t: (chinese: string) => chinese }) }));

beforeEach(() => { desktop.enabled = true; desktop.restart.mockReset().mockResolvedValue({ status: "cancelled" }); });

function setup(hasControl = true) {
  let value = sandboxEnvironmentFixture();
  const getSandboxEnvironment = vi.fn(async () => value);
  const saveSandboxEnvironment = vi.fn(async (body: SandboxEnvironmentControlRequestView) => {
    value = sandboxEnvironmentFixture(body.settings, {}, body.expected_revision + 1);
    return sandboxEnvironmentFixture(body.settings, {}, body.expected_revision + 1, false);
  });
  const client = { hasControl, getSandboxEnvironment, saveSandboxEnvironment } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const ui = <QueryClientProvider client={queries}><SandboxEnvironmentPanel client={client} /></QueryClientProvider>;
  return { client, queries, ui, getSandboxEnvironment, saveSandboxEnvironment,
    setValue: (next: typeof value) => { value = next; } };
}

const backendPicker = () => screen.getByRole("combobox", { name: "默认环境" });
const chooseBackend = (user: ReturnType<typeof userEvent.setup>, backend: "docker" | "sbx" | "local") =>
  user.selectOptions(backendPicker(), backend);

it("shows only the chosen environment, checks all three on demand and saves without claiming activation", async () => {
  const user = userEvent.setup(); const controls = setup(); render(controls.ui);
  await screen.findByRole("combobox", { name: "默认环境" });
  expect(backendPicker()).toHaveValue("local");
  expect(screen.getAllByRole("option")).toHaveLength(3);
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByText(/universal-code-sbx/u)).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "保存执行环境设置" })).toBeDisabled();
  await chooseBackend(user, "docker");
  expect(screen.getByRole("button", { name: "保存执行环境设置" })).toBeDisabled();
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  await user.type(screen.getByLabelText("镜像摘要"), `sha256:${"a".repeat(64)}`);
  expect(screen.queryByLabelText("sbx 模板")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledOnce());
  expect(controls.saveSandboxEnvironment.mock.calls[0]?.[0]).toEqual({ version: "sandbox_environment.v1", expected_revision: 1,
    settings: { default_backend: "docker", docker_enabled: true, docker_image_digest: `sha256:${"a".repeat(64)}`, sbx_enabled: false, sbx_template: "" } });
  expect(await screen.findByText(/执行环境设置已保存/u)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "检测记录" }));
  const report = screen.getByRole("dialog", { name: "环境检测记录" });
  expect(report).toHaveTextContent("本机工作区");
  expect(within(report).getAllByText("当前未启用")).toHaveLength(2);
  await user.keyboard("{Escape}");
  expect(screen.getByRole("button", { name: "检测记录" })).toHaveFocus();
  expect(desktop.restart).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "重启并读取执行环境设置" }));
  await waitFor(() => expect(desktop.restart).toHaveBeenCalledExactlyOnceWith());
});

it("identifies the running default while editing and discards unsaved backend changes locally", async () => {
  const user = userEvent.setup();
  const controls = setup();
  render(controls.ui);
  await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  expect(screen.getByText("本机工作区 · 已就绪")).toBeVisible();
  expect(screen.queryByText("当前未启用")).toBeNull();
  await user.click(screen.getByRole("button", { name: "撤销更改" }));
  expect(backendPicker()).toHaveFocus();
  expect(backendPicker()).toHaveValue("local");
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(screen.getByRole("button", { name: "保存执行环境设置" })).toBeDisabled();
  expect(controls.saveSandboxEnvironment).not.toHaveBeenCalled();
  expect(desktop.restart).not.toHaveBeenCalled();
});

it("retains the exact unknown save body across unmount and locks every backend choice until replay succeeds", async () => {
  const user = userEvent.setup(); const controls = setup();
  controls.saveSandboxEnvironment.mockRejectedValueOnce(new Error("response lost"));
  const view = render(controls.ui); await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "sbx");
  expect(screen.getByText(/universal-code-sbx/u)).toHaveTextContent("完整 SHA-256 摘要");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Sandboxes (sbx)" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  expect(await screen.findByRole("button", { name: "核对保存结果" })).toBeEnabled();
  const original = controls.saveSandboxEnvironment.mock.calls[0]?.[0];
  view.unmount(); render(controls.ui);
  expect(backendPicker()).toBeDisabled();
  expect(screen.getByRole("checkbox", { name: "启用 Docker Sandboxes (sbx)" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "核对保存结果" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledTimes(2));
  expect(controls.saveSandboxEnvironment.mock.calls[1]?.[0]).toEqual(original);
  expect(await screen.findByText(/执行环境设置已保存/u)).toBeInTheDocument();
});

it("keeps a freshly published save binding when a stale field change fires before notification", async () => {
  const user = userEvent.setup(); const controls = setup(); render(controls.ui);
  await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await screen.findByText(/执行环境设置已保存/u);
  const checkbox = screen.getByRole("checkbox", { name: "启用 Docker Engine" });
  const key = ["sandbox", "environment-save-intent"];
  const pending = { ...controls.queries.getQueryData<Record<string, unknown>>(key)!, state: "pending" };
  act(() => { controls.queries.setQueryData(key, pending); fireEvent.click(checkbox); });
  expect(controls.queries.getQueryData(key)).toEqual(pending);
  expect(checkbox).toBeChecked();
  expect(controls.saveSandboxEnvironment).toHaveBeenCalledOnce();
});

it("requires an explicit reread after revision conflict and uses the returned current revision", async () => {
  const user = userEvent.setup(); const controls = setup();
  controls.saveSandboxEnvironment.mockRejectedValueOnce(new APIRequestError("settings changed", "CONFLICT", 409));
  render(controls.ui); await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  expect(await screen.findByRole("button", { name: "重新读取配置" })).toBeInTheDocument();
  controls.setValue(sandboxEnvironmentFixture({}, {}, 4));
  await user.click(screen.getByRole("button", { name: "重新读取配置" }));
  await waitFor(() => expect(backendPicker()).toBeEnabled());
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledTimes(2));
  expect(controls.saveSandboxEnvironment.mock.calls[1]?.[0].expected_revision).toBe(4);
});

it("does not overwrite another edit when a new revision arrives during an environment check", async () => {
  const user = userEvent.setup(); const controls = setup();
  render(controls.ui); await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  controls.setValue(sandboxEnvironmentFixture({ default_backend: "sbx", sbx_enabled: true }, {}, 3));
  await user.click(screen.getByRole("button", { name: "检测环境" }));
  const reload = await screen.findByRole("button", { name: "重新读取配置" });
  expect(backendPicker()).toHaveValue("docker");
  expect(screen.getByRole("button", { name: "保存执行环境设置" })).toBeDisabled();
  expect(controls.saveSandboxEnvironment).not.toHaveBeenCalled();
  await user.click(reload);
  await waitFor(() => expect(backendPicker()).toHaveValue("sbx"));
  await chooseBackend(user, "local");
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledOnce());
  expect(controls.saveSandboxEnvironment.mock.calls[0]?.[0]).toMatchObject({
    expected_revision: 3, settings: { default_backend: "local", docker_enabled: false, sbx_enabled: true },
  });
});

it.each([400, 412])("lets a definitive rejected save (%s) be corrected without losing unknown-request recovery", async (status) => {
  const user = userEvent.setup(); const controls = setup();
  controls.saveSandboxEnvironment.mockRejectedValueOnce(new APIRequestError("request rejected", "INVALID_ARGUMENT", status));
  render(controls.ui); await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  expect(await screen.findByText(/设置未保存，请核对配置和连接权限后重试/u)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "核对保存结果" })).not.toBeInTheDocument();
  await chooseBackend(user, "sbx");
  expect(screen.getByRole("checkbox", { name: "启用 Docker Sandboxes (sbx)" })).toBeEnabled();
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Sandboxes (sbx)" }));
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledTimes(2));
  expect(controls.saveSandboxEnvironment.mock.calls[1]?.[0].settings.sbx_enabled).toBe(true);
});

it("lets a read-only connection detect environment while keeping save and enable controls disabled", async () => {
  desktop.enabled = false; const controls = setup(false); const user = userEvent.setup(); render(controls.ui);
  await screen.findByRole("combobox", { name: "默认环境" });
  expect(backendPicker()).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "检测环境" }));
  await waitFor(() => expect(controls.getSandboxEnvironment).toHaveBeenCalledTimes(2));
  expect(controls.saveSandboxEnvironment).not.toHaveBeenCalled(); expect(desktop.restart).not.toHaveBeenCalled();
});

it("retains installed settings and edits across switches and reports a hidden invalid digest", async () => {
  const user = userEvent.setup(); const controls = setup();
  const sbx_template = "org/image@sha256:" + "c".repeat(64);
  controls.setValue(sandboxEnvironmentFixture({ sbx_enabled: true, sbx_template }));
  render(controls.ui); await screen.findByRole("combobox", { name: "默认环境" });
  await chooseBackend(user, "docker");
  await user.click(screen.getByRole("checkbox", { name: "启用 Docker Engine" }));
  fireEvent.change(screen.getByLabelText("镜像摘要"), { target: { value: "sha256:bad" } });
  await chooseBackend(user, "local");
  expect(screen.getByRole("alert")).toHaveTextContent("Docker Engine");
  expect(screen.getByRole("button", { name: "保存执行环境设置" })).toBeDisabled();
  await chooseBackend(user, "docker");
  expect(screen.getByLabelText("镜像摘要")).toHaveValue("sha256:bad");
  const docker_image_digest = "sha256:" + "a".repeat(64);
  fireEvent.change(screen.getByLabelText("镜像摘要"), { target: { value: docker_image_digest } });
  await chooseBackend(user, "sbx");
  expect(screen.getByLabelText("sbx 模板")).toHaveValue(sbx_template);
  await chooseBackend(user, "local");
  expect(screen.getByText(/同时保存/u)).toHaveTextContent("Docker Engine");
  await user.click(screen.getByRole("button", { name: "保存执行环境设置" }));
  await waitFor(() => expect(controls.saveSandboxEnvironment).toHaveBeenCalledOnce());
  expect(controls.saveSandboxEnvironment.mock.calls[0]?.[0].settings).toEqual({
    default_backend: "local", docker_enabled: true, docker_image_digest, sbx_enabled: true, sbx_template,
  });
});


it("explains an unsupported environment endpoint without repeated checks on remount", async () => {
  const controls = setup();
  controls.getSandboxEnvironment.mockRejectedValue(new APIRequestError("sandbox environment is unavailable on this connection", "NOT_FOUND", 404));
  const first = render(controls.ui);
  await screen.findByText(/请在桌面端设置执行环境/u);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "检测环境" })).not.toBeInTheDocument();
  first.unmount(); render(controls.ui);
  expect(screen.getByText(/请在桌面端设置执行环境/u)).toBeVisible();
  expect(controls.getSandboxEnvironment).toHaveBeenCalledOnce();
});

it("keeps an unexpected read error visible and retries on request", async () => {
  const controls = setup();
  controls.getSandboxEnvironment.mockRejectedValueOnce(new APIRequestError("Service unavailable", "INTERNAL", 503));
  render(controls.ui);
  expect(await screen.findByRole("alert")).toHaveTextContent("Service unavailable");
  await userEvent.click(screen.getByRole("button", { name: "检测环境" }));
  expect(await screen.findByRole("combobox", { name: "默认环境" })).toHaveValue("local");
  expect(controls.getSandboxEnvironment).toHaveBeenCalledTimes(2);
});
