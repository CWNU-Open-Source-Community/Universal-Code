import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { preparationOperation, preparationView } from "../../test/project-preparation";
import { V2RecoveryProvider } from "../recovery-storage";
import { ProjectChecks } from "./project-checks";

beforeEach(() => localStorage.clear());

function setup() {
  let finish!: (value: ReturnType<typeof preparationOperation>) => void;
  const running = preparationOperation({ target: "web", state: "installing", can_cancel: true });
  const client = { baseURL: "/api/v1", hasControl: true, hasRunExecution: true,
    get: vi.fn().mockResolvedValue({ version: "project-hooks.v1", thread_id: "thread-1", workspace_id: "workspace-1", fingerprint: "",
      trusted: false, revision: 0, matches_task: true, hooks: [], state: "not_configured", message: "项目尚未配置自动动作。" }),
    getProjectPreparation: vi.fn().mockImplementation((runID: string, target: string) => Promise.resolve(preparationView({ run_id: runID, target }))),
    prepareProject: vi.fn().mockResolvedValue(preparationView({ target: "web", latest: running })),
    getProjectPreparationOperation: vi.fn().mockImplementation(() => new Promise((resolve) => { finish = resolve; })),
    cancelProjectPreparation: vi.fn(),
    listProjectActions: vi.fn().mockImplementation((runID: string, target: string) => Promise.resolve({
      protocol_version: "project-actions.v1", run_id: runID, target, backend: "docker_sandboxes", capability_grant: false,
      actions: [
        { slot: "test", command_id: ["web", "server"].includes(target) ? "test.npm" : "", configured: false, available: ["web", "server"].includes(target), target_kind: "directory", reason: "" },
        { slot: "format", command_id: "", configured: false, available: false, target_kind: "go_file", reason: "" },
      ],
    })),
    runProjectAction: vi.fn().mockResolvedValue({ protocol_version: "project-actions.v1", run_id: "run-1", slot: "test", command_id: "test.npm",
      backend: "docker_sandboxes", replayed: false, job: { ...preparationOperation().job!, id: "test-job" } }),
    getProjectActionJob: vi.fn().mockResolvedValue({ protocol_version: "project-actions.v1", run_id: "run-1", slot: "test", command_id: "test.npm",
      backend: "docker_sandboxes", replayed: false, job: { ...preparationOperation().job!, id: "test-job" } }),
    stopThreadApplicationService: vi.fn(),
  };
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = (runID = "run-1") => <LocaleProvider><QueryClientProvider client={queries}>
    <V2RecoveryProvider client={client} scopeID="project-checks-db">
      <ProjectChecks client={client as unknown as APIClient} runID={runID} threadID="thread-1" />
    </V2RecoveryProvider>
  </QueryClientProvider></LocaleProvider>;
  const { rerender } = render(ui());
  return { client, ui, rerender, complete: () => finish(preparationOperation({ target: "web" })) };
}

async function startPreparation(client: ReturnType<typeof setup>["client"]) {
  await screen.findByRole("button", { name: "准备项目" });
  fireEvent.change(screen.getByRole("textbox", { name: /^项目目录/ }), { target: { value: "./web/" } });
  fireEvent.click(screen.getByRole("button", { name: "检测目录" }));
  await waitFor(() => expect(client.getProjectPreparation).toHaveBeenCalledWith("run-1", "web", expect.any(AbortSignal)));
  fireEvent.click(await screen.findByRole("button", { name: "准备项目" }));
  await waitFor(() => expect(client.getProjectPreparationOperation).toHaveBeenCalledWith("run-1", "prep-1", expect.any(AbortSignal)));
}

it("selects the prepared subdirectory for tests only after preparation becomes ready, and resets it on Run change", async () => {
  const { client, ui, rerender, complete } = setup();
  await startPreparation(client);
  expect(screen.getByRole("textbox", { name: /测试目录/ })).toHaveValue("");
  await act(async () => complete());
  await waitFor(() => expect(screen.getByRole("textbox", { name: /测试目录/ })).toHaveValue("web"));
  await waitFor(() => expect(screen.getByRole("button", { name: "运行测试" })).toBeEnabled());
  expect(client.listProjectActions).toHaveBeenCalledWith("run-1", "web", expect.any(AbortSignal));
  fireEvent.click(screen.getByRole("button", { name: "运行测试" }));
  await waitFor(() => expect(client.runProjectAction).toHaveBeenCalledWith("run-1", "test", "web", expect.any(String)));
  rerender(ui("run-2"));
  expect(screen.getByRole("textbox", { name: /测试目录/ })).toHaveValue("");
  await waitFor(() => expect(client.listProjectActions).toHaveBeenCalledWith("run-2", ".", expect.any(AbortSignal)));
  await waitFor(() => expect(screen.queryByRole("button", { name: "运行测试" })).not.toBeInTheDocument());
});

it("runs the directory the user chose while another package was being prepared", async () => {
  const { client, complete } = setup();
  await startPreparation(client);
  const field = screen.getByRole("textbox", { name: /测试目录/ });
  fireEvent.change(field, { target: { value: "server" } });
  await waitFor(() => expect(client.listProjectActions).toHaveBeenCalledWith("run-1", "server", expect.any(AbortSignal)));
  await act(async () => complete());
  await screen.findByText("项目已准备");
  fireEvent.click(await screen.findByRole("button", { name: "运行测试" }));
  await waitFor(() => expect(client.runProjectAction).toHaveBeenCalledWith("run-1", "test", "server", expect.any(String)));
  expect(field).toHaveValue("server");
});

it("lets an explicit root selection stay empty and resumes automatic selection only on request", async () => {
  const { client, complete } = setup();
  await startPreparation(client);
  const field = screen.getByRole("textbox", { name: /测试目录/ });
  fireEvent.change(field, { target: { value: "server" } });
  fireEvent.change(field, { target: { value: "" } });
  await act(async () => complete());
  await screen.findByText("项目已准备");
  expect(field).toHaveValue("");
  fireEvent.click(screen.getByRole("button", { name: "使用已准备的测试目录：web" }));
  expect(field).toHaveValue("web");
  expect(client.runProjectAction).not.toHaveBeenCalled();
});

it("locks both target controls while a job is starting or unconfirmed and keeps its receipt bound to the submitted directory", async () => {
  const { client, complete } = setup();
  let lose!: () => void;
  client.runProjectAction.mockImplementationOnce(() => new Promise((_resolve, reject) => { lose = () => reject(new TypeError("offline")); }));
  await startPreparation(client);
  const field = screen.getByRole("textbox", { name: /测试目录/ });
  fireEvent.change(field, { target: { value: "server" } });
  await act(async () => complete());
  const shortcut = await screen.findByRole("button", { name: "使用已准备的测试目录：web" });
  await waitFor(() => expect(screen.getByRole("button", { name: "运行测试" })).toBeEnabled());
  fireEvent.click(screen.getByRole("button", { name: "运行测试" }));
  await waitFor(() => expect(client.runProjectAction).toHaveBeenCalledTimes(1));
  expect(shortcut).toBeDisabled();
  fireEvent.click(shortcut);
  expect(field).toHaveValue("server");
  await act(async () => lose());
  const check = await screen.findByRole("button", { name: "确认上次运行" });
  expect(shortcut).toBeDisabled();
  fireEvent.click(check);
  const receipt = await screen.findByRole("region", { name: "最近运行结果" });
  expect(receipt).toHaveTextContent("server");
  await waitFor(() => expect(shortcut).toBeEnabled());
  fireEvent.click(shortcut);
  expect(field).toHaveValue("web");
  expect(receipt).toHaveTextContent("server");
  expect(client.runProjectAction.mock.calls[0]).toEqual(client.runProjectAction.mock.calls[1]);
});
