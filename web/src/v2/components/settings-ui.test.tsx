import { useRef, useState } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { LocaleProvider } from "../../lib/locale";
import { SettingsDialog, SettingsTabs } from "./settings-ui";

it("renders only visited panels, keeps a draft across switches and moves the single tab stop with arrow keys", async () => {
  const user = userEvent.setup();
  const secondMounted = vi.fn();
  function Second() {
    secondMounted();
    return <input aria-label="Endpoint" />;
  }
  function Tabs() {
    const [value, setValue] = useState("first");
    return <SettingsTabs label="Tools" value={value} onChange={setValue} items={[
      { id: "first", label: "Editor", content: <input aria-label="Name" /> },
      { id: "second", label: "Server", content: <Second /> },
      { id: "third", label: "Logs", content: "Records" },
    ]} />;
  }
  render(<Tabs />);
  expect(secondMounted).not.toHaveBeenCalled();
  const editor = screen.getByRole("tab", { name: "Editor" });
  const server = screen.getByRole("tab", { name: "Server" });
  expect(editor).toHaveAttribute("tabindex", "0");
  expect(server).toHaveAttribute("tabindex", "-1");
  await user.tab();
  expect(editor).toHaveFocus();
  await user.keyboard("{ArrowRight}");
  expect(server).toHaveFocus();
  expect(server).toHaveAttribute("aria-selected", "true");
  const panel = screen.getByRole("tabpanel", { name: "Server" });
  expect(panel.id).toBe(server.getAttribute("aria-controls"));
  expect(screen.queryByRole("textbox", { name: "Name" })).toBeNull();
  await user.type(within(panel).getByRole("textbox"), "draft");
  await user.click(server);
  await user.keyboard("{Home}{ArrowLeft}");
  expect(screen.getByRole("tab", { name: "Logs" })).toHaveFocus();
  await user.keyboard("{ArrowRight}");
  expect(editor).toHaveFocus();
  await user.keyboard("{End}{ArrowLeft}");
  expect(screen.getByRole("textbox", { name: "Endpoint" })).toHaveValue("draft");
});

it("isolates the editor, wraps focus, blocks a busy dismissal and restores its opener", async () => {
  const user = userEvent.setup();
  function Editor({ busy }: { busy: boolean }) {
    const [open, setOpen] = useState(false);
    const input = useRef<HTMLInputElement>(null);
    return <>
      <button onClick={() => setOpen(true)} type="button">Edit</button>
      <SettingsDialog busy={busy} open={open} title="Settings" initialFocusRef={input}
        onClose={() => setOpen(false)} footer={<button type="button" disabled={busy}>Save</button>}>
        <input ref={input} aria-label="Name" />
      </SettingsDialog>
    </>;
  }
  const draw = (busy: boolean) => <LocaleProvider><Editor busy={busy} /></LocaleProvider>;
  const { rerender } = render(draw(false));
  const opener = screen.getByRole("button", { name: "Edit" });
  await user.click(opener);
  expect(opener.closest("[inert]")).not.toBeNull();
  const dialog = screen.getByRole("dialog", { name: "Settings" });
  expect(within(dialog).getByRole("textbox")).toHaveFocus();
  await user.tab();
  const save = within(dialog).getByRole("button", { name: "Save" });
  expect(save).toHaveFocus();
  await user.tab();
  expect(dialog.querySelector("header button")).toHaveFocus();
  await user.tab({ shift: true });
  expect(save).toHaveFocus();
  rerender(draw(true));
  expect(dialog).toHaveFocus();
  await user.tab({ shift: true });
  expect(within(dialog).getByRole("textbox")).toHaveFocus();
  await user.keyboard("{Escape}");
  await user.click(dialog.parentElement!);
  expect(dialog).toBeVisible();
  rerender(draw(false));
  await user.keyboard("{Escape}");
  expect(dialog).not.toBeInTheDocument();
  expect(opener.closest("[inert]")).toBeNull();
  expect(opener).toHaveFocus();
});
