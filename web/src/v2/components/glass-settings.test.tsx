import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLayoutEffect } from "react";
import { applyUniversalCodeTheme, initializeUniversalCodeAppearance, readUniversalCodeGlassSettings } from "../../lib/appearance";
import * as background from "../../lib/glass-background";
import { GlassSettings } from "./glass-settings";

beforeEach(() => applyUniversalCodeTheme("glass"));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  applyUniversalCodeTheme("dark", false);
  localStorage.clear();
});

it("explains the browser preview only when no native window events are available", () => {
  const view = render(<GlassSettings />);
  expect(screen.getByText(/Browser preview/)).toBeVisible();
  vi.stubGlobal("runtime", { EventsOn: vi.fn(), EventsEmit: vi.fn() });
  view.rerender(<GlassSettings />);
  expect(screen.queryByText(/Browser preview/)).not.toBeInTheDocument();
  expect(screen.queryByText(/System glass is unavailable/)).not.toBeInTheDocument();
});

it("reports the effective native material without overwriting the user's preference", async () => {
  const user = userEvent.setup();
  render(<GlassSettings />);
  const style = screen.getByRole("combobox", { name: "Windows glass style" });
  expect(style).toHaveDisplayValue("Accent Blur (experimental)");
  expect(screen.getAllByRole("option").map((option) => option.textContent))
    .toEqual(["Accent Blur (experimental)", "Acrylic", "Mica", "Mica Alt"]);
  expect(screen.queryByText(/Currently using/)).not.toBeInTheDocument();
  await user.selectOptions(style, "mica-alt");
  await act(async () => { document.documentElement.dataset.windowMaterial = "acrylic"; });
  expect(screen.getByText("Currently using Acrylic")).toBeVisible();
  expect(screen.queryByText(/Browser preview/)).not.toBeInTheDocument();
  expect(style).toHaveValue("mica-alt");
  await act(async () => { document.documentElement.dataset.windowMaterial = "unavailable"; });
  expect(screen.getByText("System glass is unavailable.")).toBeVisible();
  expect(readUniversalCodeGlassSettings().windowsBackdrop).toBe("mica-alt");
  await act(async () => { document.documentElement.dataset.windowMaterial = "mica-alt"; });
  expect(screen.queryByText(/System glass is unavailable/)).not.toBeInTheDocument();
});

it("exposes image controls only for a chosen image and resets image opacity independently", async () => {
  const user = userEvent.setup();
  const save = vi.spyOn(background, "saveGlassBackground").mockResolvedValue(undefined);
  const snapshot = vi.spyOn(background, "useGlassBackground").mockReturnValue({ busy: false });
  const view = render(<GlassSettings />);
  expect(screen.queryByRole("slider", { name: "Image opacity" })).not.toBeInTheDocument();
  expect(screen.getByText("No image selected")).toBeVisible();
  const picker = view.container.querySelector<HTMLInputElement>('input[type="file"]')!;
  const open = vi.spyOn(picker, "click");
  screen.getByRole("button", { name: "Choose image…" }).focus();
  await user.keyboard("{Enter}");
  expect(open).toHaveBeenCalledOnce();
  const file = new File(["image"], "desktop.png", { type: "image/png" });
  await user.upload(picker, file);
  expect(save).toHaveBeenCalledWith(file);
  expect(picker).toHaveValue("");

  snapshot.mockReturnValue({ busy: false, name: "desktop.png" });
  view.rerender(<GlassSettings />);
  fireEvent.change(picker, { target: { files: [] } });
  expect(save).toHaveBeenCalledOnce();
  const opacity = screen.getByRole("slider", { name: "Image opacity" });
  expect(opacity).toHaveValue("28");
  fireEvent.change(opacity, { target: { value: "100" } });
  expect(document.documentElement.style.getPropertyValue("--mist-image-opacity")).toBe("1");
  await user.click(screen.getByRole("button", { name: "Reset Image opacity" }));
  expect(document.documentElement.style.getPropertyValue("--mist-image-opacity")).toBe("0.28");
  expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("0.2");
  await user.click(screen.getByRole("button", { name: "Remove image" }));
  expect(save).toHaveBeenLastCalledWith(null);
});

it("keeps the remove action available after failing to delete a damaged image", async () => {
  const save = vi.spyOn(background, "saveGlassBackground").mockResolvedValue(undefined);
  vi.spyOn(background, "useGlassBackground").mockReturnValue({ busy: false, damaged: true, error: "storage" });
  render(<GlassSettings />);
  expect(screen.getByRole("alert")).toHaveTextContent("Could not access the image");
  expect(screen.queryByRole("slider", { name: "Image opacity" })).not.toBeInTheDocument();
  await userEvent.setup().click(screen.getByRole("button", { name: "Remove image" }));
  expect(save).toHaveBeenCalledWith(null);
});

it("keeps an unsaved image opacity and its warning across navigation and theme changes", () => {
  vi.spyOn(background, "useGlassBackground").mockReturnValue({ busy: false, name: "local.png" });
  const opacity = () => screen.getByRole("slider", { name: "Image opacity" });
  const style = document.documentElement.style;
  const first = render(<GlassSettings />);
  fireEvent.change(opacity(), { target: { value: "0" } });
  const full = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("full"); });
  fireEvent.change(opacity(), { target: { value: "100" } });
  full.mockRestore();
  first.unmount();

  const reopened = render(<GlassSettings />);
  expect(opacity()).toHaveValue("100");
  expect(style.getPropertyValue("--mist-image-opacity")).toBe("1");
  expect(screen.getByRole("alert")).toHaveTextContent("Could not save glass settings");
  expect(JSON.parse(localStorage.getItem("universal-code.glass")!)).toMatchObject({ imageOpacity: 0 });
  reopened.unmount();
  applyUniversalCodeTheme("light");
  expect(style.getPropertyValue("--mist-image-opacity")).toBe("");
  applyUniversalCodeTheme("glass");
  render(<GlassSettings />);
  expect(style.getPropertyValue("--mist-image-opacity")).toBe("1");
  expect(screen.getByRole("alert")).toHaveTextContent("Could not save glass settings");

  // A different window updated an unrelated setting before our retry.
  localStorage.setItem("universal-code.glass", JSON.stringify({ opacity: 63, imageOpacity: 0 }));
  fireEvent.change(screen.getByRole("slider", { name: "Depth" }), { target: { value: "46" } });
  expect(JSON.parse(localStorage.getItem("universal-code.glass")!)).toMatchObject({ opacity: 63, imageOpacity: 100, depth: 46 });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("catches glass changes from another window while the controls are mounting", () => {
  initializeUniversalCodeAppearance();
  function OtherWindow() {
    useLayoutEffect(() => {
      const key = "universal-code.glass";
      localStorage.setItem(key, JSON.stringify({ depth: 87 }));
      window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage }));
    }, []);
    return null;
  }
  render(<><OtherWindow /><GlassSettings /></>);
  expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.87");
  expect(screen.getByRole("slider", { name: "Depth" })).toHaveValue("87");
});

it("merges only edited fields with another window's changes, even after a failed write", () => {
  initializeUniversalCodeAppearance();
  render(<GlassSettings />);
  localStorage.setItem("universal-code.glass", JSON.stringify({ depth: 82, windowsBackdrop: "mica" }));
  fireEvent.change(screen.getByRole("slider", { name: "Glass" }), { target: { value: "64" } });
  expect(readUniversalCodeGlassSettings()).toMatchObject({ opacity: 64, depth: 82, windowsBackdrop: "mica" });
  expect(screen.getByRole("slider", { name: "Depth" })).toHaveValue("82");
  const blocked = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("full"); });
  fireEvent.change(screen.getByRole("slider", { name: "Depth" }), { target: { value: "36" } });
  blocked.mockRestore();
  localStorage.setItem("universal-code.glass", JSON.stringify({ opacity: 64, windowsBackdrop: "mica-alt" }));
  act(() => { window.dispatchEvent(new StorageEvent("storage", { key: "universal-code.glass", storageArea: localStorage })); });
  expect(screen.getByRole("slider", { name: "Glass" })).toHaveValue("64");
  expect(screen.getByRole("slider", { name: "Depth" })).toHaveValue("36");
  expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.36");
  expect(screen.getByRole("alert")).toHaveTextContent("Could not save glass settings");
  fireEvent.change(screen.getByRole("slider", { name: "Glass" }), { target: { value: "75" } });
  expect(readUniversalCodeGlassSettings()).toMatchObject({ opacity: 75, depth: 36, windowsBackdrop: "mica-alt" });
});

it("keeps the last visible values when storage becomes unreadable and merges on recovery", () => {
  localStorage.setItem("universal-code.glass", JSON.stringify({ depth: 82, windowsBackdrop: "mica" }));
  const initial = render(<GlassSettings />);
  const slider = screen.getByRole("slider", { name: "Glass" });
  const read = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
  const write = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("blocked"); });
  try {
    fireEvent.change(slider, { target: { value: "64" } });
    initial.unmount();
    render(<GlassSettings />);
    expect(screen.getByRole("slider", { name: "Glass" })).toHaveValue("64");
    expect(screen.getByRole("slider", { name: "Depth" })).toHaveValue("82");
    expect(screen.getByRole("combobox", { name: "Windows glass style" })).toHaveValue("mica");
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("mica");
    expect(screen.getByRole("alert")).toHaveTextContent("Could not save glass settings");
    expect(write).not.toHaveBeenCalled();
  } finally {
    read.mockRestore();
    write.mockRestore();
  }
  localStorage.setItem("universal-code.glass", JSON.stringify({ depth: 82, windowsBackdrop: "mica-alt" }));
  fireEvent.change(screen.getByRole("slider", { name: "Depth" }), { target: { value: "36" } });
  expect(readUniversalCodeGlassSettings()).toMatchObject({ opacity: 64, depth: 36, windowsBackdrop: "mica-alt" });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("keeps changes usable when storage is unavailable and reports invalid local files", async () => {
  const view = render(<GlassSettings />);
  const blocked = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("disabled"); });
  fireEvent.change(screen.getByRole("slider", { name: "Glass" }), { target: { value: "67" } });
  expect(screen.getByRole("alert")).toHaveTextContent("Could not save glass settings");
  blocked.mockRestore();
  fireEvent.change(screen.getByRole("slider", { name: "Depth" }), { target: { value: "77" } });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(readUniversalCodeGlassSettings()).toMatchObject({ opacity: 67, depth: 77 });
  const picker = view.container.querySelector<HTMLInputElement>('input[type="file"]')!;
  fireEvent.change(picker, { target: { files: [new File(["bad"], "invalid.svg", { type: "image/svg+xml" })] } });
  expect(await screen.findByRole("alert")).toHaveTextContent("Choose a valid PNG, JPEG or WebP");
});
