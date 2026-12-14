import { StrictMode, type ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
/// <reference types="node" />

import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Circle, Hexagon } from "lucide-react";
import type { APIClient } from "../../api/client";
import { V2ModelSettings, type V2ModelProviderPreset } from "./model-settings";
import { ModelSettingsPage } from "./model-settings-page";

const modelStyles = readFileSync("src/v2/components/settings.css", "utf8");
const modelCardRule = /\.v2-model-card\s*\{(?<body>[\s\S]*?)\}/u.exec(modelStyles)?.groups?.body ?? "";
const modelCardIconRule = /\.v2-model-card-icon\s*\{(?<body>[\s\S]*?)\}/u.exec(modelStyles)?.groups?.body ?? "";

const presets: V2ModelProviderPreset[] = [
  {
    id: "openai",
    providerName: "OpenAI",
    modelName: "GPT-5",
    icon: <Circle data-testid="openai-mark" />,
    credentialConfigured: false,
  },
  {
    id: "anthropic",
    providerName: "Anthropic",
    modelName: "Claude Opus",
    icon: <Hexagon data-testid="anthropic-mark" />,
    credentialConfigured: true,
  },
];

function client(): APIClient {
  return {
    hasProviderDefinitions: true,
    hasProviderCredentials: true,
    providerDefinitions: vi.fn().mockResolvedValue({
      version: "provider_definition_collection.v1", revision: 0, providers: [],
    }),
    providerCredentialStatuses: vi.fn().mockResolvedValue({
      protocol_version: "provider_credential.v1", items: [],
    }),
  } as unknown as APIClient;
}

function renderSettings(onSelectPreset = vi.fn(), providers = presets, initialFocusID?: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={queryClient}>
    <V2ModelSettings client={client()} onSelectPreset={onSelectPreset} presets={providers} initialFocusID={initialFocusID} />
  </QueryClientProvider>);
  return { ...view, onSelectPreset };
}

describe("V2 model settings", () => {
  it.each([
    ["diagnostics", "模型诊断"], ["pricing", "模型价格"],
  ] as const)("opens %s once from search, then keeps the catalog available after editing", async (initialPanel, label) => {
    const user = userEvent.setup();
    const connection = Object.assign(client(), {
      modelAvailability: vi.fn().mockResolvedValue({ providers: [], routes: [] }),
      listPriceSnapshots: vi.fn().mockResolvedValue({ items: [] }),
    });
    render(<StrictMode><QueryClientProvider client={new QueryClient()}>
      <ModelSettingsPage client={connection} initialPanel={initialPanel} />
    </QueryClientProvider></StrictMode>);
    const dialog = screen.getByRole("dialog", { name: label });
    expect(within(dialog).getByRole("button", { name: "关闭" })).toHaveFocus();
    expect(await within(dialog).findByText(initialPanel === "diagnostics" ? "请先添加供应商。" : "还没有价格数据。导入需要控制和模型管理权限。")).toBeVisible();
    await user.keyboard("{Escape}");
    const trigger = screen.getByRole("button", { name: label });
    expect(trigger).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("dialog", { name: label })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: /^OpenAI，/u }));
    await user.click(await screen.findByRole("button", { name: "返回模型目录" }));
    await waitFor(() => expect(screen.getByRole("button", { name: /^OpenAI，/u })).toHaveFocus());
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    if (initialPanel === "diagnostics") expect(connection.listPriceSnapshots).not.toHaveBeenCalled();
  });

  it("prioritizes saved credentials and groups other providers without repeating missing-key captions", async () => {
    renderSettings();
    const list = screen.getByRole("list", { name: "模型供应商" });
    const items = within(list).getAllByRole("listitem");
    expect(items).toHaveLength(2);
    expect(within(items[0]).getByRole("button", { name: "Anthropic，Claude Opus，已保存 API Key" }))
      .toHaveTextContent("AnthropicClaude Opus");
    expect(within(items[1]).getByRole("button", { name: /ChatGPT，订阅账户/u })).toHaveTextContent("ChatGPT订阅账户");
    expect(within(items[0]).getByText("已保存 API Key")).toBeVisible();
    expect(screen.queryByText("已接入")).not.toBeInTheDocument();
    const add = screen.getByText("添加模型供应商");
    expect(document.querySelector("details")).toBeNull();
    await userEvent.setup().click(add);
    const openAIButton = screen.getByRole("button", { name: "OpenAI，GPT-5，尚未保存 API Key" });
    expect(openAIButton).toBeVisible();
    expect(openAIButton).toHaveTextContent(/^OpenAIGPT-5$/u);
    expect(openAIButton).not.toHaveAttribute("title");
    expect(openAIButton).toHaveAttribute("data-model-provider-id", "openai");
    expect(document.querySelector("style[data-v2-model-settings]")).toBeNull();
    expect(list.querySelector("[style]")).toBeNull();
    expect(screen.getByRole("dialog", { name: "添加模型供应商" })).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(add).toHaveFocus());
  });

  it("shows the full provider list for first-time setup", () => {
    renderSettings(vi.fn(), presets.map((preset) => ({ ...preset, credentialConfigured: false })));
    expect(screen.queryByText("添加模型供应商")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /OpenAI，GPT-5/u })).toBeVisible();
    expect(screen.getByRole("button", { name: /Anthropic，Claude Opus/u })).toBeVisible();
  });

  it("keeps provider icons decorative and uses the theme's paired foreground and background colors", () => {
    renderSettings(vi.fn(), [presets[0]!]);

    const openAIButton = screen.getByRole("button", { name: /OpenAI，GPT-5/u });
    const icon = within(openAIButton).getByTestId("openai-mark");
    expect(icon.closest(".v2-model-card-icon")).toHaveAttribute("aria-hidden", "true");
    expect(modelCardIconRule).toContain("background: var(--universal-code-primary-bg)");
    expect(modelCardIconRule).toContain("color: var(--universal-code-primary-fg)");
    expect(modelStyles).toMatch(/\.v2-model-card-icon svg\s*\{\s*color: currentColor/u);
  });

  it("clips the native provider button and its inset icon to their own rounded edges", () => {
    renderSettings();

    expect(modelCardRule).toContain("-webkit-appearance: none");
    expect(modelCardRule).toContain("appearance: none");
    expect(modelCardRule).toContain("background-clip: padding-box");
    expect(modelCardRule).toContain("min-height: 54px");
    expect(modelCardRule).toContain("overflow: hidden");
    expect(modelCardIconRule).toContain("border-radius: var(--universal-code-radius-control)");
    expect(modelCardIconRule).toContain("overflow: hidden");
  });

  it("falls back to solid system colors for contrast preferences without motion transforms", () => {
    renderSettings();

    expect(modelStyles).toMatch(/@media \(prefers-reduced-transparency: reduce\)\s*\{[^@]*?\.v2-model-card\s*\{[^}]*background: var\(--v2-floating-surface\)/u);
    expect(modelStyles).toContain("@media (prefers-contrast: more)");
    expect(modelStyles).toContain("@media (forced-colors: active)");
    expect(modelStyles).toContain("background: Canvas");
    expect(modelStyles).toContain("border: 2px solid ButtonText");
    expect(modelStyles).toContain("background: Highlight");
    expect(modelStyles).toContain("color: HighlightText");
    expect(modelStyles).toContain("forced-color-adjust: auto");
    expect(modelStyles).toContain("transform: none !important");
  });

  it("activates a preset with the keyboard and passes its native button trigger", async () => {
    const user = userEvent.setup();
    const onSelectPreset = vi.fn();
    renderSettings(onSelectPreset);

    await user.tab();
    expect(screen.getByRole("button", { name: "添加模型供应商" })).toHaveFocus();
    await user.keyboard("{Enter}");
    const openAIButton = screen.getByRole("button", { name: /OpenAI，GPT-5/u });
    await waitFor(() => expect(screen.getByRole("button", { name: "关闭" })).toHaveFocus());
    await user.tab();
    expect(openAIButton).toHaveFocus();
    await user.keyboard("{Enter}");

    expect(onSelectPreset).toHaveBeenCalledTimes(1);
    expect(onSelectPreset).toHaveBeenCalledWith(presets[0], openAIButton);
  });


  it("edits saved custom connections from the main list without opening another catalog", async () => {
    const user = userEvent.setup();
    const connection = client();
    vi.mocked(connection.providerDefinitions).mockResolvedValue({
      revision: 3, version: "provider_definition_collection.v1", providers: [{
        id: "custom-service", display_name: "Team service", default_model: "team-1", models: ["team-1"],
        version: "provider_definition.v1", endpoint_url: "https://team.example.invalid/v1",
        enabled: true, revision: 1, advanced_config: {}, note: "", website_url: "",
        transport: "openai_responses", search_mode: "disabled", native_web_search_capability: "unsupported",
      }],
    });
    render(<QueryClientProvider client={new QueryClient()}>
      <V2ModelSettings client={connection} presets={[]} onSelectPreset={vi.fn()} />
    </QueryClientProvider>);
    const row = () => screen.getByRole("button", { name: /Team service，team-1/u });
    await user.click(await screen.findByRole("button", { name: /Team service，team-1/u }));
    expect(screen.getByLabelText("供应商 ID")).toHaveValue("custom-service");
    expect(screen.getByLabelText("默认模型")).toHaveValue("team-1");
    await user.click(screen.getByRole("button", { name: "取消" }));
    await waitFor(() => expect(row()).toHaveFocus());
  });

  it("opens a blank connection directly and restores focus on return", async () => {
    const user = userEvent.setup();
    renderSettings(vi.fn(), [presets[0]!]);
    const customButton = screen.getByRole("button", { name: "自定义供应商" });
    await waitFor(() => expect(customButton).toBeEnabled());
    await user.click(customButton);
    expect(await screen.findByRole("heading", { name: "添加供应商" })).toBeVisible();
    await waitFor(() => expect(screen.getByLabelText("供应商 ID")).toHaveFocus());
    await user.click(screen.getByRole("button", { name: "返回模型目录" }));
    expect(screen.getByRole("heading", { name: "模型" })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: "自定义供应商" })).toHaveFocus());
  });

  it("restores both steps of keyboard focus after leaving a provider editor opened from Add provider", async () => {
    const user = userEvent.setup();
    renderSettings(vi.fn(), presets, "openai");
    await waitFor(() => expect(screen.getByRole("button", { name: /^OpenAI，/u })).toHaveFocus());
    await user.keyboard("{Escape}");
    const add = () => screen.getByRole("button", { name: "添加模型供应商" });
    expect(add()).toHaveFocus();
    await user.keyboard("{Enter}");
    await user.click(screen.getByRole("button", { name: "自定义供应商" }));
    await user.click(screen.getByRole("button", { name: "取消" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "自定义供应商" })).toHaveFocus());
    await user.keyboard("{Escape}");
    expect(add()).toHaveFocus();
  });
});

function render(ui: ReactElement, options?: RenderOptions) {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const Wrapper = options?.wrapper;
  return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
