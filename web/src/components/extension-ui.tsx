import type { ReactNode } from "react";
import { useIsMutating } from "@tanstack/react-query";
import { useLocale, type LocaleText } from "../lib/locale";
import { SettingsDialog } from "../v2/components/settings-ui";
import "./extension-onboarding.css";

export const extensionChange = ["extension-settings"];

export function ExtensionDialog({ title, onClose, children }: {
  title: string; onClose: () => void; children: ReactNode;
}) {
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  return <SettingsDialog open title={title} busy={busy} onClose={onClose} wide>
    <div className="extension-stack">{children}</div>
  </SettingsDialog>;
}

export function ExtensionRow({ name, description, state, action, onOpen, children }: {
  name: string; description?: ReactNode; state?: string; action?: string; onOpen: () => void; children?: ReactNode;
}) {
  const { t } = useLocale();
  const label = action ?? t("管理", "Manage");
  return <article className="v2-setting-row">
    <div><strong>{name}</strong>{description && <span>{description}</span>}</div>
    <div className="v2-setting-value">
      {state && <span>{stateLabel(state, t)}</span>}
      {children}
      <button className="v2-settings-button" type="button" aria-label={label + " " + name} onClick={onOpen}>
        {label}
      </button>
    </div>
  </article>;
}

export function InfoList({ items }: { items: [string, ReactNode][] }) {
  return <dl className="extension-info">
    {items.map(([label, value]) => value ? <div key={label}><dt>{label}</dt><dd>{value}</dd></div> : null)}
  </dl>;
}

export function stateLabel(state: string, t: LocaleText) {
  const labels: Record<string, [string, string]> = {
    trusted: ["已信任", "Trusted"], partial: ["结果不完整", "Partial results"],
    configured: ["已配置", "Configured"], crashed: ["异常退出", "Crashed"], protocol_error: ["协议错误", "Protocol error"],
    failed_closed: ["失败并中止", "Failed and blocked"], failed_continue: ["失败后继续", "Failed and continued"],
    output_capped: ["输出已截断", "Output truncated"],
    staged: ["待审查", "Awaiting review"], discovery_approved: ["待获取工具", "Ready for discovery"],
    capabilities_pending: ["待启用", "Ready to enable"], approved: ["已审查", "Reviewed"],
    pending_review: ["待审查", "Awaiting review"], reviewed: ["已审查", "Reviewed"],
    enabled: ["已启用", "Enabled"], disabled: ["已停用", "Disabled"], revoked: ["已撤销", "Revoked"],
    quarantined: ["需重新审查", "Review needed"], rolled_back: ["已回退", "Rolled back"],
    ready: ["已就绪", "Ready"], healthy: ["运行正常", "Healthy"], starting: ["正在启动", "Starting"],
    stopped: ["已停止", "Stopped"], degraded: ["需检查", "Needs attention"], failed: ["失败", "Failed"],
    unavailable: ["不可用", "Unavailable"], unknown: ["未检查", "Not checked"],
    completed: ["已完成", "Completed"], denied: ["已拒绝", "Denied"], cancelled: ["已取消", "Cancelled"],
    timed_out: ["已超时", "Timed out"], current: ["成功", "Success"], stale: ["已过期", "Out of date"],
  };
  const label = labels[state];
  return label ? t(...label) : state.replaceAll("_", " ");
}

export function capabilityLabel(name: string, t: LocaleText) {
  const labels: Record<string, string> = {
    tools: t("工具", "Tools"), resources: t("资源", "Resources"), prompts: t("提示词", "Prompts"),
    skills: t("技能", "Skills"), mcp: t("MCP 服务", "MCP servers"), mcp_servers: t("MCP 服务", "MCP servers"),
    hooks: t("自动化规则", "Hooks"), ui: t("界面", "Interface"),
  };
  return labels[name] ?? name;
}
