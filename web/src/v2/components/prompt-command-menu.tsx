import { useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { SquareSlash, Settings2, Trash2, X } from "lucide-react";
import { useModalFocusTrap } from "../../hooks/use-modal-focus-trap";
import { useLocale } from "../../lib/locale";
import { moveMenuFocus } from "../menu-focus";
import { createPromptCommand, deletePromptCommand, expandPromptCommand,
  maximumPromptCommandBodyBytes, PromptCommandError, promptCommandIssueText,
  readPromptCommands, sortedPromptCommands, updatePromptCommand,
  type PromptCommand, type PromptCommandInput } from "../../lib/prompt-commands";

// The "/" menu mirrors the built-in session slash-command surface for the
// operator's own stored commands. Selection only ever inserts text into the
// composer draft: the operator reviews and sends it themselves, so the menu
// cannot bypass any policy, tool, or permission surface.
export function V2PromptCommandMenu({ storage, slash, onSelect, focusEditor }: {
  storage: Storage | undefined;
  slash: { name: string; args: string };
  onSelect: (expanded: string) => void;
  focusEditor?: () => void;
}) {
  const { t } = useLocale();
  const [managing, setManaging] = useState(false);
  const [revision, setRevision] = useState(0);
  const id = useId();
  const commands = useMemo(() => sortedPromptCommands(readPromptCommands(storage)), [storage, revision]);
  const matches = useMemo(() => commands.filter((command) => command.name.startsWith(slash.name)), [commands, slash.name]);
  // Keep typing in the editor until the user explicitly enters the menu with Shift+Tab.
  if (managing) {
    return <V2PromptCommandManager storage={storage} onClose={() => {
      setManaging(false);
      setRevision((value) => value + 1);
    }} />;
  }
  return <div aria-label={t("自定义指令", "Custom commands")} className="v2-prompt-command-menu" id={id} role="menu"
    onKeyDown={(event) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        focusEditor?.();
      } else moveMenuFocus(event);
    }}>
    {matches.length === 0 && <p className="v2-prompt-command-empty" role="status">
      {slash.name ? t("没有匹配的指令。", "No matching commands.") : t("指令库还是空的。", "The command library is empty.")}
    </p>}
    {matches.map((command) => <button className="v2-prompt-command-item" data-command={command.name} key={command.id}
      onMouseDown={(event) => event.preventDefault()} role="menuitem" tabIndex={-1} type="button"
      onClick={() => onSelect(expandPromptCommand(command.body, slash.args))}>
      <SquareSlash aria-hidden="true" size={14} />
      <span><strong>/{command.name}</strong>{command.title && <small>{command.title}</small>}</span>
    </button>)}
    <div className="v2-prompt-command-menu-footer">
      <button className="v2-prompt-command-manage" role="menuitem" type="button"
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => {
          // The menu unmounts. Let the dialog capture the persistent editor as its return target.
          focusEditor?.();
          setManaging(true);
        }}>
        <Settings2 aria-hidden="true" size={14} />
        <span>{t("管理指令库…", "Manage commands…")}</span>
      </button>
    </div>
  </div>;
}

interface ManagerFormState {
  id: string | null;
  name: string;
  title: string;
  body: string;
}

// The manager is a plain client-side CRUD dialog over the operator's own
// stored commands. It never executes a body, never sends one, and grants no
// authority: the worst outcome of a hostile stored command is text appearing
// in the operator's own draft.
function V2PromptCommandManager({ storage, onClose }: {
  storage: Storage | undefined;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const nameRef = useRef<HTMLInputElement>(null);
  const id = useId();
  const dialogRef = useModalFocusTrap<HTMLDivElement>(true, onClose, false, nameRef, { isolateBackground: true });
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<ManagerFormState>({ id: null, name: "", title: "", body: "" });
  const [error, setError] = useState<string>("");
  const commands = useMemo(() => sortedPromptCommands(readPromptCommands(storage)), [storage, revision]);
  const refresh = () => setRevision((value) => value + 1);
  const submit = () => {
    const input: PromptCommandInput = { name: form.name.trim(), title: form.title.trim(), body: form.body };
    try {
      if (form.id === null) createPromptCommand(storage, input);
      else updatePromptCommand(storage, form.id, input);
      setError("");
      setForm({ id: null, name: "", title: "", body: "" });
      refresh();
    } catch (failure) {
      setError(failure instanceof PromptCommandError ? failure.message : promptCommandIssueText("storage_unavailable"));
    }
  };
  const remove = (command: PromptCommand) => {
    try {
      deletePromptCommand(storage, command.id);
      if (form.id === command.id) setForm({ id: null, name: "", title: "", body: "" });
      nameRef.current?.focus();
      setError("");
      refresh();
    } catch (failure) {
      setError(failure instanceof PromptCommandError ? failure.message : promptCommandIssueText("storage_unavailable"));
    }
  };
  const overlay = <div className="v2-overlay" role="presentation"
    onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
    <div aria-labelledby={id} className="v2-dialog v2-prompt-command-manager" role="dialog" aria-modal="true" ref={dialogRef} tabIndex={-1}>
      <header>
        <span><SquareSlash aria-hidden="true" size={17} /></span>
        <h2 id={id}>{t("管理自定义指令", "Manage custom commands")}</h2>
        <button aria-label={t("关闭", "Close")} type="button" onClick={onClose}><X aria-hidden="true" size={16} /></button>
      </header>
      <form className="v2-prompt-command-form" onSubmit={(event) => { event.preventDefault(); submit(); }}>
        <div className="v2-prompt-command-row">
          <label>/ <input aria-label={t("指令名", "Command name")} ref={nameRef} maxLength={32} onChange={(event) =>
            setForm((current) => ({ ...current, name: event.target.value }))} placeholder="release-check"
            value={form.name} /></label>
          <label><span className="sr-only">{t("标题", "Title")}</span>
            <input aria-label={t("标题（可选）", "Title (optional)")} maxLength={128} onChange={(event) =>
              setForm((current) => ({ ...current, title: event.target.value }))} placeholder={t("标题（可选）", "Title (optional)")}
              value={form.title} /></label>
        </div>
        <textarea aria-label={t("指令内容", "Command body")} aria-describedby={`${id}-hint`} maxLength={maximumPromptCommandBodyBytes}
          onChange={(event) => setForm((current) => ({ ...current, body: event.target.value }))}
          placeholder={t("要插入草稿的指令内容", "Prompt to insert into the draft")}
          rows={6} value={form.body} />
        <p className="v2-prompt-command-hint" id={`${id}-hint`}>
          {t("$ARGUMENTS 会替换为指令名后的文字。", "$ARGUMENTS expands to the text after the command name.")}
        </p>
        {error && <p role="alert">{error}</p>}
        <div className="v2-prompt-command-row">
          <button type="submit">{form.id === null ? t("新建指令", "Create command") : t("保存修改", "Save changes")}</button>
          {form.id !== null && <button type="button" onClick={() => {
            setForm({ id: null, name: "", title: "", body: "" });
            nameRef.current?.focus();
          }}>
            {t("改为新建", "Switch to creating")}</button>}
        </div>
      </form>
      <ul className="v2-prompt-command-list">
        {commands.map((command) => <li key={command.id}>
          <div><strong>/{command.name}</strong>{command.title && <small>{command.title}</small>}</div>
          <div className="v2-prompt-command-actions">
            <button type="button" onClick={() => {
              setForm({ id: command.id, name: command.name, title: command.title, body: command.body });
              nameRef.current?.focus();
            }}>{t("编辑", "Edit")}</button>
            <button aria-label={t(`删除 /${command.name}`, `Delete /${command.name}`)} type="button"
              onClick={() => remove(command)}><Trash2 aria-hidden="true" size={14} /></button>
          </div>
        </li>)}
        {commands.length === 0 && <li className="v2-prompt-command-empty">{t("还没有保存任何指令。", "No saved commands yet.")}</li>}
      </ul>
    </div>
  </div>;
  return typeof document === "undefined" ? overlay : createPortal(overlay, document.body);
}
