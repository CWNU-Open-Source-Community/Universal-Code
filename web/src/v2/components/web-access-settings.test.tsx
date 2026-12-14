import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import type { WebAccessMode } from "../../api/types";
import { LocaleProvider } from "../../lib/locale";
import { V2Settings } from "./settings";

function setup(threadID = "", initialMode: WebAccessMode = "rules", initialTargets: string[] = []) {
  const onChange = vi.fn(); const onSelect = vi.fn(); const get = vi.fn(); const setRunWebAccess = vi.fn();
  const client = { get, setRunWebAccess } as unknown as APIClient;
  const queries = new QueryClient();
  const tree = (mode: WebAccessMode, targets: string[]) => <LocaleProvider><QueryClientProvider client={queries}>
    <V2Settings client={client} section="configuration" threadID={threadID} workspaces={[]}
      defaultWebAccessMode={mode} defaultWebAccessTargets={targets} onDefaultWebAccessChange={onChange}
      onSelectSection={onSelect} onOpenHistory={vi.fn()} />
  </QueryClientProvider></LocaleProvider>;
  const view = render(tree(initialMode, initialTargets));
  return { ...view, onChange, onSelect, get, setRunWebAccess,
    redraw: (mode: WebAccessMode, targets: string[] = []) => view.rerender(tree(mode, targets)) };
}

beforeEach(() => localStorage.setItem("universal-code.locale.v1", "zh-CN"));

it("configures new conversations without requiring an open task and exposes only supported modes", async () => {
  const fixture = setup();
  expect(screen.getByRole("heading", { name: "网页访问", level: 1 })).toBeInTheDocument();
  const select = screen.getByRole("combobox", { name: "网页搜索模式" });
  expect(select).toBeEnabled(); expect(select).toHaveValue("rules");
  expect(select).toHaveAccessibleDescription(/其他网站会请求批准/u);
  expect(within(select).getAllByRole("option").map((item) => item.textContent)).toEqual([
    "禁止搜索", "规则搜索", "完全访问",
  ]);
  expect(fixture.onChange).not.toHaveBeenCalled();
  expect(fixture.get).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: "管理网页权限" })).not.toBeInTheDocument();
});

it("shows the configured search provider separately from domain permissions without running a search", async () => {
  const user = userEvent.setup();
  const model = "deepseek-v4-flash";
  const id = "official-deepseek";
  const onSelect = vi.fn();
  const providerDefinitions = vi.fn().mockResolvedValue({ providers: [
    { id, enabled: true, models: [model], search_mode: "provider_native", revision: 7 },
  ] });
  const availableModelRoutes = vi.fn().mockResolvedValue({ routes: [
    { model, provider_id: id, definition_revision: 7, selectable: true },
  ] });
  const client = { hasModelControl: true, hasProviderDefinitions: true, providerDefinitions, availableModelRoutes } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (mode: WebAccessMode) => <LocaleProvider><QueryClientProvider client={queries}>
    <V2Settings client={client} section="configuration" threadID="" workspaces={[]}
      defaultWebAccessMode={mode} onDefaultWebAccessChange={vi.fn()} onOpenHistory={vi.fn()} onSelectSection={onSelect} />
  </QueryClientProvider></LocaleProvider>;
  const view = render(tree("disabled"));
  expect(availableModelRoutes).not.toHaveBeenCalled();
  expect(providerDefinitions).not.toHaveBeenCalled();
  view.rerender(tree("rules"));
  expect(await screen.findByText("DeepSeek V4 Flash · 供应商内置搜索")).toBeVisible();
  expect(screen.getByRole("combobox", { name: "网页搜索模式" })).toHaveValue("rules");
  expect(availableModelRoutes).toHaveBeenCalledOnce();
  expect(providerDefinitions).toHaveBeenCalledOnce();
  await user.click(screen.getByRole("button", { name: "模型设置" }));
  expect(onSelect).toHaveBeenCalledWith("models");
  queries.setQueryData(["v2", "provider-definitions"], { providers: [
    { id, enabled: true, models: [model], search_mode: "web", revision: 8 },
  ] });
  expect(await screen.findByText("请检查默认模型")).toBeVisible();
  expect(screen.queryByText(/DuckDuckGo/u)).not.toBeInTheDocument();
  view.rerender(tree("disabled"));
  expect(screen.queryByText("默认模型的搜索来源")).not.toBeInTheDocument();
});

it("saves full and disabled defaults without changing the current task", async () => {
  const fixture = setup("current-thread", "rules", ["docs.example.org"]); const user = userEvent.setup();
  const select = screen.getByRole("combobox", { name: "网页搜索模式" });
  await user.selectOptions(select, "full");
  expect(fixture.onChange).toHaveBeenLastCalledWith("full", []);
  fixture.redraw("full");
  expect(screen.getByText(/直接读取公网 HTTPS 网页/u)).toBeVisible();
  expect(screen.queryByRole("button", { name: "编辑域名" })).not.toBeInTheDocument();
  await user.selectOptions(select, "disabled");
  expect(fixture.onChange).toHaveBeenLastCalledWith("disabled", []);
  fixture.redraw("disabled");
  expect(screen.getByText("关闭新的网页搜索与抓取，已保存的网页仍可阅读。")).toBeVisible();
  expect(fixture.get).not.toHaveBeenCalled(); expect(fixture.setRunWebAccess).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "管理网页权限" }));
  expect(fixture.onSelect.mock.calls).toEqual([["task-web"]]);
});

it("confirms canonical exact domains before saving the new-conversation rules", async () => {
  const fixture = setup(); const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "编辑域名" }));
  const editor = screen.getByRole("textbox", { name: "新对话允许的 HTTPS 域名" });
  await user.type(editor, "HTTPS://Docs.Example.COM:443/\ndocs.example.com");
  await user.click(screen.getByRole("button", { name: "检查域名" }));
  expect(fixture.onChange).not.toHaveBeenCalled();
  const dialog = screen.getByRole("dialog", { name: "保存新对话网页规则？" });
  expect(within(dialog).getByText("docs.example.com")).toBeVisible();
  await user.click(within(dialog).getByRole("button", { name: "保存域名" }));
  expect(fixture.onChange).toHaveBeenCalledExactlyOnceWith("rules", ["docs.example.com"]);
  await waitFor(() => expect(screen.getByRole("button", { name: "编辑域名" })).toHaveFocus());
});

it("rejects broad or path-bearing default rules and supports keyboard focus", async () => {
  setup(); const user = userEvent.setup();
  await user.tab(); expect(screen.getByRole("combobox", { name: "网页搜索模式" })).toHaveFocus();
  await user.tab(); await user.keyboard("{Enter}");
  const editor = screen.getByRole("textbox", { name: "新对话允许的 HTTPS 域名" });
  await user.type(editor, "*.example.com\nhttps://example.net/path\nlocalhost");
  expect(screen.getByRole("alert")).toHaveTextContent("只接受无路径、查询或通配符");
  expect(screen.getByRole("button", { name: "检查域名" })).toBeDisabled();
});
