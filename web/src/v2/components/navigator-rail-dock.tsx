import { useCallback, useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent } from "react";
import { History, Library, Search, Settings, SquarePen } from "lucide-react";
import { SegmentedControl } from "../../components/segmented-control";
import { useLocale } from "../../lib/locale";
import type { V2Route } from "../navigation";
import "./navigator-rail-dock.css";

interface GlassRailProps {
  page: V2Route["kind"] | "settings";
  compact?: boolean;
  sidebarVisible: boolean;
  searchOpen: boolean;
  onNew: () => void;
  onSidebar: () => void;
  onSearch: () => void;
  onHistory: () => void;
  onSettings: () => void;
}

type Position = { side: "left" | "right"; y: number };
type Drag = {
  pointer: number;
  capture: Element;
  startX: number;
  startY: number;
  offsetX: number;
  offsetY: number;
  travelX: number;
  travelY: number;
};
const origin: Position = { side: "left", y: .5 };
const clamp = (value: number) => Math.max(0, Math.min(1, value));
export const glassRailKey = "universal-code.glass-rail.v1";

function readPosition(): Position {
  try {
    const value = JSON.parse(localStorage.getItem(glassRailKey) ?? "null");
    if ((value?.side === "left" || value?.side === "right") && Number.isFinite(value.y)) {
      return { side: value.side, y: clamp(value.y) };
    }
  } catch { /* Storage is optional for window layout. */ }
  return origin;
}

export function GlassRail({ page, compact = false, sidebarVisible, searchOpen,
  onNew, onSidebar, onSearch, onHistory, onSettings }: GlassRailProps) {
  const { t } = useLocale();
  const [position, setPosition] = useState(readPosition);
  const [preview, setPreview] = useState<{ x: number; y: number }>();
  const drag = useRef<Drag | null>(null);
  const suppressClick = useRef(false);
  const active = page === "settings" ? "settings" : sidebarVisible && searchOpen ? "search"
    : page === "history" ? "history" : sidebarVisible ? "sidebar" : page === "new" ? "new" : null;

  const save = (next: Position) => {
    setPosition(next);
    try { localStorage.setItem(glassRailKey, JSON.stringify(next)); }
    catch { /* Keep the in-memory position if storage is unavailable. */ }
  };
  const cancel = useCallback(() => {
    const current = drag.current;
    if (!current) return;
    drag.current = null;
    suppressClick.current = true;
    setPreview(undefined);
    if (current.capture.hasPointerCapture?.(current.pointer)) current.capture.releasePointerCapture?.(current.pointer);
  }, []);
  useEffect(() => {
    if (compact) { cancel(); return; }
    window.addEventListener("blur", cancel);
    window.addEventListener("resize", cancel);
    return () => {
      window.removeEventListener("blur", cancel);
      window.removeEventListener("resize", cancel);
    };
  }, [cancel, compact]);

  const start = (event: PointerEvent<HTMLElement>) => {
    if (drag.current || event.button !== 0) return;
    suppressClick.current = false;
    if (compact || !(event.target instanceof Element)) return;
    const nav = event.currentTarget;
    const box = nav.getBoundingClientRect();
    const bounds = nav.parentElement!.getBoundingClientRect();
    // Leave normal clicks on the original button, including when pressing an SVG path.
    const capture = event.target.closest("button") ?? nav;
    if (!capture.setPointerCapture) return;
    try { capture.setPointerCapture(event.pointerId); }
    catch { return; } // A released pointer cannot start a new gesture.
    drag.current = {
      pointer: event.pointerId, capture, startX: event.clientX, startY: event.clientY,
      offsetX: box.left - bounds.left, offsetY: box.top - bounds.top,
      travelX: bounds.width - box.width, travelY: bounds.height - box.height,
    };
  };
  const move = (event: PointerEvent<HTMLElement>, release = false) => {
    const current = drag.current;
    if (!current || current.pointer !== event.pointerId) return;
    // A mouse released outside the window can return without a pointerup.
    // Only a real pointerup should commit the new position.
    if (compact || (!release && event.pointerType === "mouse" && event.buttons === 0)) {
      cancel();
      return;
    }
    if (release) drag.current = null;
    const dx = event.clientX - current.startX;
    const dy = event.clientY - current.startY;
    if (!suppressClick.current && Math.hypot(dx, dy) < 5) return;
    suppressClick.current = true;
    const x = current.travelX > 0 ? clamp((current.offsetX + dx) / current.travelX) : 0;
    const y = current.travelY > 0 ? clamp((current.offsetY + dy) / current.travelY) : position.y;
    if (release) {
      save({ side: x < .5 ? "left" : "right", y });
      setPreview(undefined);
    } else setPreview({ x, y });
  };
  const moveByKey = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (drag.current || event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey || event.nativeEvent.isComposing) return;
    const step = event.shiftKey ? .25 : .1;
    switch (event.key) {
      case "ArrowLeft": save({ ...position, side: "left" }); break;
      case "ArrowRight": save({ ...position, side: "right" }); break;
      case "ArrowUp": save({ ...position, y: clamp(position.y - step) }); break;
      case "ArrowDown": save({ ...position, y: clamp(position.y + step) }); break;
      case "Home": save(origin); break;
      default: return;
    }
    event.preventDefault();
  };

  const grip = t("移动悬浮栏", "Move floating toolbar");
  const tip = t("拖动或用方向键移动，单击换边，Home 复位", "Drag or use arrows to move, click to switch sides, Home to reset");
  return <div className="v2-glass-rail" data-side={position.side} data-v2-no-drag="true">
    <nav aria-label={t("悬浮工具栏", "Floating toolbar")} className="v2-glass-rail-nav" tabIndex={-1}
      data-dragging={preview ? "" : undefined}
      style={{ "--rail-x": preview?.x ?? (position.side === "left" ? 0 : 1), "--rail-y": preview?.y ?? position.y } as CSSProperties}
      onPointerDown={start} onPointerMove={(event) => move(event)} onPointerUp={(event) => move(event, true)}
      onPointerCancel={(event) => { if (drag.current?.pointer === event.pointerId) cancel(); }}
      onLostPointerCapture={(event) => { if (drag.current?.pointer === event.pointerId) cancel(); }}
      onKeyDown={(event) => {
        if (event.key === "Escape" && drag.current) { event.preventDefault(); cancel(); }
      }}
      onClickCapture={(event) => {
        if (drag.current || (suppressClick.current && event.detail !== 0)) {
          event.preventDefault();
          event.stopPropagation();
        }
      }}>
      <SegmentedControl className="v2-glass-rail-keys">
        <button type="button" aria-label={t("新建对话", "Start a conversation")} aria-pressed={active === "new"} onClick={onNew}>
          <SquarePen aria-hidden="true" size={19} />
        </button>
        <button type="button" aria-label={t("浏览历史记录", "Browse history")} aria-pressed={active === "history"} onClick={onHistory}>
          <History aria-hidden="true" size={20} />
        </button>
        <button type="button" aria-label={t("搜索全部对话", "Search all chats")} aria-pressed={active === "search"} onClick={onSearch}>
          <Search aria-hidden="true" size={20} />
        </button>
        {compact ? <span className="v2-glass-rail-divider" aria-hidden="true" />
          : <button type="button" aria-label={grip} aria-description={tip} title={tip} className="v2-glass-rail-grip"
            onKeyDown={moveByKey} onClick={() => save({ ...position, side: position.side === "left" ? "right" : "left" })} />}
        <button type="button" aria-label={page === "settings" ? t("设置侧栏", "Settings sidebar") : t("项目与对话", "Projects and chats")}
          aria-pressed={active === "sidebar"} aria-expanded={sidebarVisible} aria-controls="v2-sidebar-panel" onClick={onSidebar}>
          <Library aria-hidden="true" size={20} />
        </button>
        <button type="button" aria-label={t("工作台设置", "Workbench settings")} aria-pressed={active === "settings"} onClick={onSettings}>
          <Settings aria-hidden="true" size={20} />
        </button>
      </SegmentedControl>
    </nav>
  </div>;
}
