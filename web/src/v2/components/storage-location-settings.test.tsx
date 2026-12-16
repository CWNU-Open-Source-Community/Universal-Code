import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import type { NativeStorageBridge } from "../../lib/desktop-storage";
import { LocaleProvider } from "../../lib/locale";
import { StorageLocationSettings } from "./storage-location-settings";

const chooseWorkspace = vi.hoisted(() => vi.fn());
vi.mock("../../lib/desktop-bridge", () => ({ chooseDesktopProjectlessDirectory: chooseWorkspace }));

const home = "C:\\Users\\Someone\\.universal-code";
const target = "D:\\应用数据";
const token = "c".repeat(64);
const initial = { version: "projectless_directory.v1", directory_path: "D:\\Projects", default_directory_path: "C:\\Documents\\Universal-Code" };
const choice = { status: "selected", selection: { directory_path: target, handle: token, name: "" } };

function fixture(overrides: Partial<NativeStorageBridge> = {}) {
  let pending = "";
  const bridge = {
    GetStorageLocations: vi.fn(async () => ({ directory: home, managed: false, pending, failed: false })),
    ChooseApplicationDirectory: vi.fn().mockResolvedValue(choice),
    ScheduleDataMigration: vi.fn(async () => { pending = target; }),
    CancelDataMigration: vi.fn(async () => { pending = ""; }),
    ResetProjectlessDirectory: vi.fn().mockResolvedValue({ ...initial, directory_path: initial.default_directory_path }),
    OpenStorageDirectory: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  };
  const client = { getProjectlessDirectory: vi.fn().mockResolvedValue(initial) } as unknown as APIClient;
  const cache = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<LocaleProvider><QueryClientProvider client={cache}><StorageLocationSettings
    client={client} bridge={bridge} queryKey={["v2", "projectless-directory"]} />
  </QueryClientProvider></LocaleProvider>);
  return { bridge, user: userEvent.setup() };
}

it("reviews the native choice, never sends paths, keeps the old location until restart and cancels the move", async () => {
  const { user, bridge } = fixture();
  const move = await screen.findByRole("button", { name: "迁移应用数据" });
  await user.click(move);
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(home)).toBeVisible();
  expect(dialog.getByText(target)).toBeVisible();
  expect(bridge.ScheduleDataMigration).not.toHaveBeenCalled();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(move).toHaveFocus());
  await user.click(move);
  await user.click(await screen.findByRole("button", { name: "下次启动时迁移" }));
  await waitFor(() => expect(bridge.ScheduleDataMigration).toHaveBeenCalledExactlyOnceWith(token));
  const cancel = await screen.findByRole("button", { name: "取消迁移" });
  expect(screen.getByText(home)).toBeVisible();
  expect(screen.getByText(target)).toBeVisible();
  await user.click(cancel);
  await waitFor(() => expect(screen.queryByText(target)).not.toBeInTheDocument());
  expect(bridge.CancelDataMigration).toHaveBeenCalledExactlyOnceWith();
});

it("opens configured folders by kind, resets the workspace and never schedules an app move", async () => {
  const { bridge, user } = fixture();
  await user.click(await screen.findByRole("button", { name: "打开应用数据文件夹" }));
  await user.click(screen.getByRole("button", { name: "打开工作区默认文件夹" }));
  expect(bridge.OpenStorageDirectory).toHaveBeenNthCalledWith(1, "data");
  expect(bridge.OpenStorageDirectory).toHaveBeenNthCalledWith(2, "workspace");
  await user.click(screen.getByRole("button", { name: "恢复默认" }));
  expect(await screen.findByText(initial.default_directory_path)).toBeVisible();
  expect(screen.queryByRole("button", { name: "恢复默认" })).not.toBeInTheDocument();
  chooseWorkspace.mockResolvedValueOnce(null).mockResolvedValueOnce(initial);
  await user.click(screen.getByRole("button", { name: "更改新工作区文件夹" }));
  expect(screen.getByText(initial.default_directory_path)).toBeVisible();
  await user.click(screen.getByRole("button", { name: "更改新工作区文件夹" }));
  expect(await screen.findByText(initial.directory_path)).toBeVisible();
  expect(bridge.ScheduleDataMigration).not.toHaveBeenCalled();
});

it("keeps native cancellation quiet, rejects invalid handles and shows a useful folder error", async () => {
  const select = vi.fn().mockResolvedValueOnce({ status: "cancelled", selection: null })
    .mockResolvedValueOnce({ ...choice, selection: { ...choice.selection, handle: target } })
    .mockRejectedValueOnce("FAILED_PRECONDITION: storage_not_empty");
  const { user, bridge } = fixture({ ChooseApplicationDirectory: select });
  const move = await screen.findByRole("button", { name: "迁移应用数据" });
  await user.click(move);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.click(move);
  expect(await screen.findByRole("alert")).toHaveTextContent("本机");
  await user.click(move);
  expect(await screen.findByRole("alert")).toHaveTextContent("空文件夹");
  expect(bridge.ScheduleDataMigration).not.toHaveBeenCalled();
});

it("explains a managed location while keeping workspace controls available", async () => {
  fixture({ GetStorageLocations: vi.fn().mockResolvedValue({ managed: true, directory: home, pending: "", failed: false }) });
  expect(await screen.findByText(/UNIVERSAL_CODE_HOME/u)).toBeVisible();
  expect(screen.queryByRole("button", { name: "迁移应用数据" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "更改新工作区文件夹" })).toBeEnabled();
});

it("surfaces a failed move so it can be cancelled without switching storage", async () => {
  fixture({ GetStorageLocations: vi.fn().mockResolvedValue({ managed: false, directory: home, pending: target, failed: true }) });
  expect(await screen.findByRole("alert")).toHaveTextContent("仍在使用原目录");
  expect(screen.getByText(home)).toBeVisible();
  expect(screen.getByRole("button", { name: "取消迁移" })).toBeEnabled();
});
