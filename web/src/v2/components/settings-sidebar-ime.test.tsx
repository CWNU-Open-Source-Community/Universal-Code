import { fireEvent, render, screen } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { V2SettingsSidebar } from "./settings-sidebar";

describe("settings search input method confirmation", () => {
  // 外观 (Chinese) and 字体 (also used in Japanese) both match Appearance.
  it.each([
    ["外观", true, 13],
    ["外观", false, 229],
    ["字体", true, 13],
    ["字体", false, 229],
  ] as const)("leaves %s in the field on Enter (isComposing=%s, keyCode=%s)", (query, isComposing, keyCode) => {
    const onSelect = vi.fn();
    render(<LocaleProvider><V2SettingsSidebar section="general" onBack={vi.fn()} onSelect={onSelect} /></LocaleProvider>);
    const search = screen.getByRole("searchbox");
    search.focus();
    fireEvent.change(search, { target: { value: query } });

    // A composing Enter (or the final keydown marked 229 after compositionend)
    // belongs to the input method, not the first matching settings category.
    const allowed = fireEvent.keyDown(search, { key: "Enter", keyCode, isComposing });
    expect.soft(onSelect).not.toHaveBeenCalled();
    expect.soft(search).toHaveValue(query);
    expect(allowed).toBe(true);
    expect(search).toHaveFocus();

    // The user can still explicitly open the same result with the next Enter.
    expect(fireEvent.keyDown(search, { key: "Enter", keyCode: 13, isComposing: false })).toBe(false);
    expect(onSelect).toHaveBeenCalledExactlyOnceWith("appearance");
    expect(search).toHaveValue("");
    expect(search).toHaveFocus();
  });
});
