import { useLayoutEffect, useRef, useState } from "react";
import { RotateCcw, Search } from "lucide-react";
import { useLocale } from "../../lib/locale";
import { eventShortcut, isAltGraphTextInput, saveChatPreferences, shortcutBinding, shortcutCommands, shortcutLabel,
  useChatPreferences, validShortcut, type ShortcutCommand } from "../chat-preferences";
import { V2ConfirmDialog } from "./dialog";

export function V2KeyboardSettings() {
  const { t } = useLocale();
  const preferences = useChatPreferences();
  const [query, setQuery] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const wasReset = useRef(false);
  const [recording, setRecording] = useState<ShortcutCommand | "keySearch" | null>(null);
  const [error, setError] = useState<{ key?: ShortcutCommand; message: string }>();
  const [resetOpen, setResetOpen] = useState(false);
  useLayoutEffect(() => {
    if (!resetOpen && wasReset.current) { input.current?.focus(); wasReset.current = false; }
  }, [resetOpen]);
  const save = (shortcuts: typeof preferences.shortcuts, key?: ShortcutCommand) => {
    try {
      saveChatPreferences({ shortcuts });
      setError(undefined);
      setRecording(null);
      if (resetOpen) { wasReset.current = true; setQuery(""); setResetOpen(false); }
    } catch {
      setError({ key, message: t("未能保存快捷键，请检查本机存储后重试。", "Could not save shortcuts. Check local storage and try again.") });
    }
  };
  const custom = shortcutCommands.filter((command) => shortcutBinding(preferences, command.id) !== command.binding);
  const matched = shortcutCommands.filter((command) =>
    [command.zh, command.en, shortcutLabel(shortcutBinding(preferences, command.id))].some((text) =>
      text.toLowerCase().includes(query.trim().toLowerCase())));
  const general = new Set<ShortcutCommand>(["settings", "sidebar", "composer", "modelPicker"]);
  const groups = [
    { label: t("聊天", "Chats"), items: matched.filter(({ id }) => !general.has(id)) },
    { label: t("界面与输入", "Interface and input"), items: matched.filter(({ id }) => general.has(id)) },
  ];
  return <>
    <header className="v2-settings-heading">
      <h1>{t("快捷键", "Keyboard shortcuts")}</h1>
      {custom.length > 0 &&
        <button type="button" className="v2-settings-button" onClick={() => { setError(undefined); setResetOpen(true); }}>
          <RotateCcw aria-hidden="true" size={14} />{t("恢复全部默认快捷键", "Reset all shortcuts")}</button>}
    </header>
    <div className="v2-shortcut-search" onBlur={(event) => {
      if (recording === "keySearch" && !event.currentTarget.contains(event.relatedTarget)) setRecording(null);
    }}>
      <label><Search size={16} aria-hidden="true" />
        <input ref={input} type="search" aria-label={t("搜索快捷键", "Search shortcuts")}
          placeholder={recording === "keySearch" ? t("请按组合键…", "Press shortcut…") : t("搜索快捷键", "Search shortcuts")}
          readOnly={recording === "keySearch"} value={query} onChange={(event) => { setQuery(event.target.value); setError(undefined); }}
          data-shortcut-recorder={recording === "keySearch" || undefined}
          onKeyDown={(event) => {
            if (event.nativeEvent.isComposing || isAltGraphTextInput(event.nativeEvent)) return;
            if (event.key === "Escape" && (recording || query)) {
              event.preventDefault(); event.stopPropagation();
              if (!recording) setQuery("");
              setRecording(null);
              return;
            }
            if (recording !== "keySearch") return;
            if (event.key === "Tab") { setRecording(null); return; }
            event.preventDefault(); event.stopPropagation();
            const binding = eventShortcut(event.nativeEvent);
            if (binding) { setQuery(shortcutLabel(binding)); setRecording(null); }
          }} />
      </label>
      <button type="button" className="v2-settings-button" aria-pressed={recording === "keySearch"} onClick={() => {
        if (recording !== "keySearch") setQuery("");
        setRecording(recording === "keySearch" ? null : "keySearch");
        input.current?.focus();
      }}>{recording === "keySearch" ? t("取消录制", "Cancel recording") : t("录制按键", "Record keys")}</button>
    </div>
    {groups.map((group) => group.items.length > 0 && <section className="v2-settings-section v2-shortcut-list" key={group.label}>
      <h2>{group.label}</h2>
      {group.items.map((command) => {
        const binding = shortcutBinding(preferences, command.id);
        const label = t(command.zh, command.en);
        const listening = recording === command.id;
        return <div className="v2-shortcut-row" key={command.id}>
          <div><span>{label}</span>
            {error?.key === command.id ? <small role="alert">{error.message}</small>
              : listening && <small>{t("Delete 清除，Esc 取消", "Delete to clear, Esc to cancel")}</small>}
          </div>
          {binding !== command.binding &&
            <button type="button" className="v2-settings-button v2-shortcut-reset"
              aria-label={t("恢复" + label + "默认快捷键", "Reset shortcut for " + label)}
              onClick={(event) => {
                const conflict = shortcutCommands.find(({ id }) => id !== command.id && shortcutBinding(preferences, id) === command.binding);
                if (conflict) {
                  setError({ key: command.id, message: t("默认组合键已用于「" + conflict.zh + "」。", "The default shortcut is used by “" + conflict.en + "”.") });
                  return;
                }
                const shortcuts = { ...preferences.shortcuts };
                delete shortcuts[command.id];
                event.currentTarget.parentElement?.querySelector<HTMLButtonElement>(".v2-shortcut-binding")?.focus();
                save(shortcuts, command.id);
              }}><RotateCcw size={14} aria-hidden="true" /></button>}
          <button type="button" className="v2-settings-button v2-shortcut-binding"
            aria-label={t("修改" + label + "快捷键", "Change shortcut for " + label)}
            aria-pressed={listening} data-shortcut-recorder={listening || undefined}
            onClick={() => { setError(undefined); setRecording(listening ? null : command.id); }}
            onBlur={() => { if (listening) setRecording(null); }}
            onKeyDown={(event) => {
              if (!listening || isAltGraphTextInput(event.nativeEvent)) return;
              if (event.key === "Tab") { setRecording(null); setError(undefined); return; }
              event.preventDefault(); event.stopPropagation();
              if (event.nativeEvent.isComposing || event.keyCode === 229 || event.repeat) return;
              if (event.key === "Escape") { setRecording(null); setError(undefined); return; }
              if (event.key === "Backspace" || event.key === "Delete") {
                save({ ...preferences.shortcuts, [command.id]: "" }, command.id);
                return;
              }
              const next = eventShortcut(event.nativeEvent);
              if (!next) return;
              if (!validShortcut(next, command.id)) {
                setError({ key: command.id, message: t("系统或编辑器已占用此组合键。", "This shortcut is reserved for the system, browser or text editing.") });
                return;
              }
              const conflict = shortcutCommands.find(({ id }) => id !== command.id && shortcutBinding(preferences, id) === next);
              if (conflict) {
                setError({ key: command.id, message: t("已用于「" + conflict.zh + "」。", "Already used by “" + conflict.en + "”.") });
                return;
              }
              save({ ...preferences.shortcuts, [command.id]: next }, command.id);
            }}><kbd>{listening ? t("请按组合键…", "Press shortcut…") : binding ? shortcutLabel(binding) : t("未设置", "Unassigned")}</kbd></button>
        </div>;
      })}
    </section>)}
    {!matched.length && <p role="status">{t("没有匹配的快捷键", "No matching shortcuts")}</p>}
    <V2ConfirmDialog open={resetOpen} title={t("恢复全部默认快捷键？", "Reset all shortcuts?")}
      description={t("自定义的按键和已清除的绑定都会恢复默认值。", "Custom and unassigned shortcuts will return to their defaults.")}
      confirmLabel={t("恢复默认", "Reset")} error={error?.message}
      onCancel={() => { setResetOpen(false); setError(undefined); }}
      onConfirm={() => save({})} />
  </>;
}
