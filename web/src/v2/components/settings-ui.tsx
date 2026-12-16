import { useId, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { useModalFocusTrap } from "../../hooks/use-modal-focus-trap";
import { useLocale } from "../../lib/locale";
import { SegmentedControl } from "../../components/segmented-control";
import "./settings-ui.css";

interface SettingsTab<ID extends string> {
  id: ID;
  label: string;
  content: ReactNode;
}

// Keep an edited panel mounted on return, without querying every tool on entry.
function TabPanel({ active, id, children }: { active: boolean; id: string; children: ReactNode }) {
  const [visited, setVisited] = useState(active);
  if (active && !visited) setVisited(true);
  return <div role="tabpanel" id={id} aria-labelledby={id + "-tab"} className="v2-settings-tab-panel"
    hidden={!active} tabIndex={0}>{(active || visited) && children}</div>;
}

export function SettingsTabs<ID extends string>({ label, value, items, onChange }: {
  label: string;
  value: ID;
  items: readonly SettingsTab<ID>[];
  onChange: (id: ID) => void;
}) {
  const prefix = useId();
  const tabList = useRef<HTMLDivElement>(null);
  if (!items.length) return null;
  const selected = items.some((item) => item.id === value) ? value : items[0].id;
  const move = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const target = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
      : event.key === "ArrowLeft" ? (index + items.length - 1) % items.length
      : event.key === "ArrowRight" ? (index + 1) % items.length : -1;
    if (target < 0) return;
    event.preventDefault();
    event.stopPropagation();
    tabList.current?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[target]?.focus();
    if (items[target].id !== selected) onChange(items[target].id);
  };
  return <>
    <SegmentedControl aria-label={label} className="v2-settings-tabs" ref={tabList} role="tablist">
      {items.map((item, index) => <button aria-controls={prefix + item.id}
        aria-selected={item.id === selected} id={prefix + item.id + "-tab"} key={item.id}
        onClick={() => { if (item.id !== selected) onChange(item.id); }}
        onKeyDown={(event) => move(event, index)} role="tab" tabIndex={item.id === selected ? 0 : -1}
        type="button">{item.label}</button>)}
    </SegmentedControl>
    {items.map((item) => <TabPanel active={item.id === selected} id={prefix + item.id}
      key={item.id}>{item.content}</TabPanel>)}
  </>;
}

export function SettingsDialog({ open, title, onClose, busy = false, footer, wide = false,
  initialFocusRef, returnFocusRef, children }: {
  open: boolean;
  title: string;
  onClose: () => void;
  busy?: boolean;
  footer?: ReactNode;
  wide?: boolean;
  initialFocusRef?: RefObject<HTMLElement | null>;
  returnFocusRef?: RefObject<HTMLElement | null>;
  children: ReactNode;
}) {
  const { t } = useLocale();
  const titleID = useId();
  const dialog = useModalFocusTrap<HTMLElement>(open, onClose, busy, initialFocusRef,
    { isolateBackground: true, returnFocusRef });
  if (!open) return null;
  return createPortal(<div className="v2-overlay v2-settings-overlay" role="presentation"
    onMouseDown={(event) => { if (!busy && event.target === event.currentTarget) onClose(); }}>
    <section aria-busy={busy} aria-labelledby={titleID} aria-modal="true"
      className={"v2-settings-dialog" + (wide ? " is-wide" : "")} ref={dialog} role="dialog" tabIndex={-1}>
      <header><h2 id={titleID}>{title}</h2>
        <button aria-label={t("关闭", "Close")} disabled={busy} onClick={onClose}
          type="button"><X aria-hidden="true" size={17} /></button>
      </header>
      <div className="v2-settings-dialog-body">{children}</div>
      {footer && <footer>{footer}</footer>}
    </section>
  </div>, document.body);
}
