import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { vi } from "vitest";
import { DesktopSkillPreviewDialog } from "./desktop-skill-preview";

vi.mock("../lib/locale", () => ({
  useLocale: () => ({ locale: "zh-CN", setLocale: () => undefined,
    t: (chinese: string) => chinese }),
}));

const bridgeMocks = vi.hoisted(() => ({
  install: vi.fn(),
  select: vi.fn(),
}));

vi.mock("../lib/desktop-bridge", () => ({
  selectDesktopSkillPreview: bridgeMocks.select,
  installDesktopSkillPackage: bridgeMocks.install,
  desktopErrorMessage: (value: unknown) => value instanceof Error ? value.message : "failed",
}));

describe("DesktopSkillPreviewDialog", () => {
  beforeEach(() => {
    bridgeMocks.install.mockReset();
    bridgeMocks.select.mockReset();
  });

  it("returns focus to the opener on Escape both before and after selecting a package", async () => {
    function Preview() {
      const [open, setOpen] = useState(false);
      return <>
        <button onClick={() => setOpen(true)} type="button">Preview</button>
        <DesktopSkillPreviewDialog open={open} onClose={() => setOpen(false)} />
      </>;
    }
    bridgeMocks.select.mockResolvedValue(skillPreview());
    const user = userEvent.setup();
    render(<Preview />);
    const opener = screen.getByRole("button", { name: "Preview" });
    await user.tab();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "关闭" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(opener).toHaveFocus();

    await user.keyboard("{Enter}");
    await user.click(screen.getByRole("button", { name: "选择 SKILL.md、plugin.json 或 .zip" }));
    await screen.findByText("review-helper");
    await user.keyboard("{Escape}");
    expect(opener).toHaveFocus();
  });

  it("renders bounded metadata with no path or install command", async () => {
    bridgeMocks.select.mockResolvedValue(skillPreview());
    const user = userEvent.setup();
    const { container } = render(<DesktopSkillPreviewDialog open onClose={vi.fn()} />);
    await user.click(screen.getByRole("button", { name: "选择 SKILL.md、plugin.json 或 .zip" }));

    expect(await screen.findByText("review-helper")).toBeInTheDocument();
    expect(screen.getByText("结构已验证，待确认安装")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /安装/ })).not.toBeInTheDocument();
    expect(container.textContent).not.toContain("C:\\");
    expect(container.textContent).not.toContain("source_path");
  });

  it("requires confirmation and installs through the inert native boundary", async () => {
    bridgeMocks.select.mockResolvedValue(skillPreview());
    bridgeMocks.install.mockResolvedValue({
      protocol_version: "desktop_skill_package_install.v1",
      name: "review-helper", version: "1.0.0", surface: "code",
      trust_class: "operator_installed_untrusted", archive_sha256: "b".repeat(64),
      package_fingerprint: "c".repeat(64), replayed: false, recovered_pending: false,
      import_command_execution: false, import_network_access: false,
      import_provider_calls: false, tool_capability_grant: false,
      run_selection_authorized: false, context_injection_authorized: false,
      receipt: { protocol_version: "operation_receipt.v1", kind: "skill_package_install",
        outcome: "installed", durable: true, replayed: false, retry_safe: true,
        retry_strategy: "same_operation_key", recovery_action: "none",
        cleanup_state: "not_applicable" },
    });
    const user = userEvent.setup();
    render(<DesktopSkillPreviewDialog installationEnabled open onClose={vi.fn()} />);
    await user.click(screen.getByRole("button", { name: "选择 SKILL.md、plugin.json 或 .zip" }));
    const install = await screen.findByRole("button", { name: "安装" });
    expect(install).toBeDisabled();
    await user.click(screen.getByRole("checkbox"));
    await user.click(install);
    expect(bridgeMocks.install).toHaveBeenCalledWith(expect.objectContaining({
      name: "review-helper", confirmation_handle: "D".repeat(43),
    }), "code", expect.stringMatching(/^desktop-skill-install-/));
    expect(await screen.findByText(/已登记到 code/)).toBeInTheDocument();
  });

  it("shows native staging as awaiting separate review without a fabricated receipt", async () => {
    bridgeMocks.select.mockResolvedValue({ protocol_version: "desktop_skill_package_preview.v1",
      package_protocol: "plugin-installation.v2", format: "agent-skills", name: "native-skill", version: "",
      archive_sha256: "a".repeat(64), archive_bytes: 2048, entry_count: 4, skill_count: 1,
      validated: true, confirmation_handle: "D".repeat(43), confirmation_expires_at: "2026-10-03T01:00:00Z" });
    bridgeMocks.install.mockResolvedValue({ protocol_version: "plugin-installation.v2", replayed: false,
      installation: { manifest: { name: "native-skill" }, state: "staged" } });
    const user = userEvent.setup();
    render(<DesktopSkillPreviewDialog installationEnabled open onClose={vi.fn()} />);
    await user.click(screen.getByRole("button", { name: "选择 SKILL.md、plugin.json 或 .zip" }));
    expect(await screen.findByText("原文件已保留。安装后需审阅并启用。")).toBeInTheDocument();
    expect(screen.queryByText("配置档")).not.toBeInTheDocument();
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "安装" }));
    expect(await screen.findByText(/请到扩展设置审阅并启用/)).toBeInTheDocument();
  });

  it("keeps cancellation inert and reports bounded errors", async () => {
    const user = userEvent.setup();
    bridgeMocks.select.mockResolvedValueOnce(null).mockRejectedValueOnce(new Error("selection unavailable"));
    render(<DesktopSkillPreviewDialog open onClose={vi.fn()} />);
    const choose = screen.getByRole("button", { name: "选择 SKILL.md、plugin.json 或 .zip" });
    await user.click(choose);
    expect(screen.queryByText("结构已验证，待确认安装")).not.toBeInTheDocument();
    await user.click(choose);
    expect(await screen.findByRole("alert")).toHaveTextContent("selection unavailable");
  });
});

function skillPreview() {
  return {
    protocol_version: "desktop_skill_package_preview.v1",
    package_protocol: "skill_package.v1", skill_protocol: "skill.v1",
    name: "review-helper", version: "1.0.0", profiles: ["review"],
    declared_tools: ["workspace_list"], declared_tool_count: 1,
    content_bytes: 128, content_token_upper_bound: 32,
    archive_sha256: "b".repeat(64), package_fingerprint: "c".repeat(64),
    archive_bytes: 512, uncompressed_bytes: 384, entry_count: 2,
    trust_class: "operator_installed_untrusted", risk_codes: ["untrusted_instructions"],
    executable_asset_count: 0, install_hook_count: 0,
    import_command_execution: false, import_network_access: false,
    import_provider_calls: false, tool_capability_grant: false,
    installation_authorized: false, validated: true,
    confirmation_handle: "D".repeat(43),
    confirmation_expires_at: "2026-07-18T10:05:00Z",
  };
}
