import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import { sandboxEnvironmentFixture } from "../../test/sandbox-environment";
import { EnvironmentSettings } from "./environment-settings";

const native = vi.hoisted(() => ({ read: vi.fn(), save: vi.fn() }));
vi.mock("../../lib/desktop-terminal-settings", () => ({ desktopTerminalSettingsAvailable: () => true,
  getDesktopTerminalSettings: native.read, saveDesktopTerminalSettings: native.save }));

it("loads only the requested tab, keeps drafts and exposes the active panel's actions", async () => {
  const user = userEvent.setup();
  native.read.mockResolvedValue({ revision: 1, settings: { agent_control: "manual", manual_ttl_seconds: 300,
    default_shell: "auto" }, shells: [], can_save: true });
  const getSandboxEnvironment = vi.fn().mockResolvedValue(sandboxEnvironmentFixture());
  const client = { hasControl: true, getSandboxEnvironment } as unknown as APIClient;
  const { container } = render(<QueryClientProvider client={new QueryClient()}>
    <EnvironmentSettings client={client} initialTab="terminal" />
  </QueryClientProvider>);

  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  expect(screen.getByRole("tab", { name: "Terminal" })).toHaveAttribute("aria-selected", "true");
  const duration = await screen.findByRole("spinbutton");
  await user.clear(duration); await user.type(duration, "180");
  expect(getSandboxEnvironment).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "Save terminal settings" })).toBeEnabled();

  await user.click(screen.getByRole("tab", { name: "Default environment" }));
  const picker = await screen.findByRole("combobox", { name: "Default environment" });
  expect(screen.queryByRole("button", { name: "Save terminal settings" })).not.toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  await user.selectOptions(picker, "docker");
  await user.click(screen.getByRole("checkbox", { name: "Enable Docker Engine" }));
  expect(screen.getByRole("button", { name: "Save execution environments" })).toBeEnabled();
  await user.click(screen.getByRole("tab", { name: "Terminal" }));
  expect(duration).toHaveValue(180);
  await user.keyboard("{ArrowLeft}");
  expect(picker).toHaveValue("docker");
  expect(screen.getByRole("checkbox", { name: "Enable Docker Engine" })).toBeChecked();
  expect(container.querySelector("details")).toBeNull();
  expect(getSandboxEnvironment).toHaveBeenCalledOnce();
  expect(native.save).not.toHaveBeenCalled();
});

it("does not request settings on a client without environment support", () => {
  render(<QueryClientProvider client={new QueryClient()}>
    <EnvironmentSettings client={{} as APIClient} />
  </QueryClientProvider>);
  expect(screen.getByText("Configure the execution environment in the desktop app.")).toBeVisible();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
});

it("localizes known environment diagnostics and preserves unknown details", async () => {
  const value = sandboxEnvironmentFixture({ sbx_enabled: true });
  value.backends[1].blockers = [
    { code: "DOCKER_ENGINE_START_REQUIRED", message: "安装并启动 Docker Engine。" },
    { code: "NEW_DIAGNOSTIC", message: "Host-specific advice" },
  ];
  value.backends[2].blockers = [
    { code: "disabled", message: "启用 Docker Sandboxes，保存设置并重启应用。" },
    { code: "BACKEND_DISABLED", message: "在环境设置中启用此后端，保存后重新启动应用。" },
  ];
  const client = { hasControl: true, getSandboxEnvironment: vi.fn().mockResolvedValue(value) } as unknown as APIClient;
  render(<QueryClientProvider client={new QueryClient()}><EnvironmentSettings client={client} /></QueryClientProvider>);
  await userEvent.click(await screen.findByRole("button", { name: "Check report" }));
  const report = screen.getByRole("dialog", { name: "Environment report" });
  expect(report).toHaveTextContent("Install and start Docker Engine");
  expect(report).toHaveTextContent("Host-specific advice");
  expect(screen.getByText("Enabled on next launch.")).toBeVisible();
  expect(report.textContent).not.toMatch(/[\u3400-\u9fff]/u);
});
