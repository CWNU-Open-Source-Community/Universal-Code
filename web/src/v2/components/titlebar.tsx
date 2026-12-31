import { ArrowLeft, Image, Maximize2, Minimize2, Minus, PanelLeft, Square, X } from "lucide-react";
import type { Ref } from "react";
import { desktopBridgeAvailable } from "../../lib/desktop-bridge";
import { useLocale } from "../../lib/locale";
import {
  closeDesktopWindow,
  minimiseDesktopWindow,
  toggleDesktopWindowMaximised,
} from "../../lib/desktop-window";

export function V2Titlebar({ sidebarVisible, sidebarToggleRef, onToggleSidebar, onBack, onAppearance, compact, onToggleCompact, canGoBack = false }: {
  sidebarVisible: boolean;
  sidebarToggleRef?: Ref<HTMLButtonElement>;
  onToggleSidebar: () => void;
  onBack: () => void;
  onAppearance?: () => void;
  compact?: boolean;
  onToggleCompact?: () => void;
  canGoBack?: boolean;
}) {
  const { t } = useLocale();
  const desktop = desktopBridgeAvailable();
  const foldLabel = compact ? t("展开工作台", "Expand workbench") : t("收起到悬浮栏", "Collapse to floating toolbar");
  return <header className="v2-titlebar">
    {!compact && <div className="v2-titlebar-navigation" data-v2-no-drag="true">
      <button aria-controls="v2-sidebar-panel" aria-label={sidebarVisible ? t("隐藏侧栏", "Hide sidebar") : t("显示侧栏", "Show sidebar")}
        aria-pressed={sidebarVisible} onClick={onToggleSidebar} ref={sidebarToggleRef} type="button">
        <PanelLeft aria-hidden="true" size={16} />
      </button>
      <button aria-label={t("返回", "Back")} disabled={!canGoBack} onClick={onBack} type="button">
        <ArrowLeft aria-hidden="true" size={17} />
      </button>
    </div>}
    <div className="v2-titlebar-drag-region" data-v2-drag="true" />
    {(onAppearance || onToggleCompact) && <div className="v2-titlebar-navigation v2-glass-actions" data-v2-no-drag="true">
      {!compact && <button type="button" aria-label={t("背景与外观", "Background and appearance")}
        title={t("背景与外观", "Background and appearance")} onClick={onAppearance}>
        <Image aria-hidden="true" size={17} />
      </button>}
      {onToggleCompact && <button type="button" aria-label={foldLabel} title={foldLabel} onClick={onToggleCompact}>
        {compact ? <Maximize2 aria-hidden="true" size={16} /> : <Minimize2 aria-hidden="true" size={16} />}
      </button>}
    </div>}
    {desktop && !compact && <div aria-label={t("窗口控制", "Window controls")} className="v2-window-controls"
      data-v2-no-drag="true">
      <button aria-label={t("最小化", "Minimize")} onClick={() => void minimiseDesktopWindow()} type="button">
        <Minus aria-hidden="true" size={16} />
      </button>
      <button aria-label={t("最大化", "Maximize")} onClick={() => void toggleDesktopWindowMaximised()} type="button">
        <Square aria-hidden="true" size={13} />
      </button>
      <button aria-label={t("关闭", "Close")} className="close" onClick={() => void closeDesktopWindow()} type="button">
        <X aria-hidden="true" size={17} />
      </button>
    </div>}
  </header>;
}
