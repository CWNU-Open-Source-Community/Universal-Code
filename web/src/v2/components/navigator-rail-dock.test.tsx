import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { GlassRail, glassRailKey } from "./navigator-rail-dock";

function actions() {
  return { onNew: vi.fn(), onSidebar: vi.fn(), onSearch: vi.fn(), onHistory: vi.fn(), onSettings: vi.fn() };
}
const button = (name: string) => screen.getByRole("button", { name });
const rail = () => screen.getByRole("navigation", { name: "Floating toolbar" });

function draggable() {
  const props = actions();
  render(<GlassRail {...props} page="new" sidebarVisible={false} searchOpen={false} />);
  const nav = rail();
  const target = button("Start a conversation");
  nav.parentElement!.getBoundingClientRect = () => new DOMRect(16, 47, 960, 670);
  nav.getBoundingClientRect = () => new DOMRect(16, 247, 60, 270);
  target.setPointerCapture = vi.fn();
  target.hasPointerCapture = vi.fn(() => true);
  target.releasePointerCapture = vi.fn();
  const point = (x: number, y: number, pointerId = 1) => ({ button: 0, pointerId, clientX: x, clientY: y });
  fireEvent.pointerDown(target.querySelector("svg")!, point(40, 270));
  return { props, nav, target, point };
}

afterEach(() => {
  cleanup();
  localStorage.removeItem(glassRailKey);
});

it("activates existing actions with the keyboard and follows the current surface", async () => {
  const user = userEvent.setup();
  const props = actions();
  const view = render(<GlassRail {...props} page="new" sidebarVisible={false} searchOpen={false} />);
  expect(button("Start a conversation")).toHaveAttribute("aria-pressed", "true");
  for (const action of [props.onNew, props.onHistory, props.onSearch, null, props.onSidebar, props.onSettings]) {
    await user.tab();
    if (action) {
      await user.keyboard("{Enter}");
      expect(action).toHaveBeenCalledTimes(1);
    }
  }
  view.rerender(<GlassRail {...props} page="thread" sidebarVisible searchOpen />);
  expect(button("Search all chats")).toHaveAttribute("aria-pressed", "true");
  expect(button("Projects and chats")).toHaveAttribute("aria-expanded", "true");
  view.rerender(<GlassRail {...props} page="settings" sidebarVisible searchOpen />);
  expect(button("Workbench settings")).toHaveAttribute("aria-pressed", "true");
  expect(screen.getAllByRole("button", { pressed: true })).toHaveLength(1);
  expect(button("Settings sidebar")).toHaveAttribute("aria-controls", "v2-sidebar-panel");
});

it("snaps only on release, bounds the position and suppresses the click following a drag", () => {
  const { props, nav, target, point } = draggable();
  expect(target.setPointerCapture).toHaveBeenCalledWith(1);
  fireEvent.pointerMove(target, point(850, 40, 2));
  fireEvent.pointerUp(target, point(850, 40, 2));
  expect(nav).not.toHaveAttribute("data-dragging");
  fireEvent.pointerMove(target, point(670, 370));
  expect(nav).toHaveAttribute("data-dragging");
  expect(nav.style.getPropertyValue("--rail-x")).toBe("0.7");
  expect(nav.style.getPropertyValue("--rail-y")).toBe("0.75");
  expect(localStorage.getItem(glassRailKey)).toBeNull();
  fireEvent.pointerUp(target, point(670, 900));
  expect(nav.parentElement).toHaveAttribute("data-side", "right");
  expect(nav).not.toHaveAttribute("data-dragging");
  expect(JSON.parse(localStorage.getItem(glassRailKey)!)).toEqual({ side: "right", y: 1 });
  fireEvent.click(target, { detail: 1 });
  expect(props.onNew).not.toHaveBeenCalled();
  fireEvent.click(target, { detail: 0 });
  expect(props.onNew).toHaveBeenCalledTimes(1);
  fireEvent.pointerDown(target, point(70, 80));
  fireEvent.pointerUp(target, point(71, 79));
  fireEvent.click(target, { detail: 1 });
  expect(props.onNew).toHaveBeenCalledTimes(2);
});

it.each(["blur", "resize", "cancel", "escape", "lost"])("rolls back an interrupted drag on %s", (reason) => {
  const { nav, target, point } = draggable();
  fireEvent.pointerMove(target, point(720, -100));
  expect(nav.style.getPropertyValue("--rail-y")).toBe("0");
  if (reason === "cancel") fireEvent.pointerCancel(target, point(720, -100));
  if (reason === "lost") fireEvent.lostPointerCapture(target, point(720, -100));
  if (reason === "escape") fireEvent.keyDown(target, { key: "Escape" });
  if (reason === "blur") fireEvent.blur(window);
  if (reason === "resize") fireEvent.resize(window);
  fireEvent.pointerUp(target, point(720, -100));
  expect(nav.style.getPropertyValue("--rail-y")).toBe("0.5");
  expect(nav).not.toHaveAttribute("data-dragging");
  expect(nav.parentElement).toHaveAttribute("data-side", "left");
  expect(localStorage.getItem(glassRailKey)).toBeNull();
});

it("restores a relative position and keeps the grip usable without storage", () => {
  const component = <GlassRail {...actions()} page="history" sidebarVisible={false} searchOpen={false} />;
  localStorage.setItem(glassRailKey, "broken");
  const view = render(component);
  const grip = button("Move floating toolbar");
  fireEvent.keyDown(grip, { key: "ArrowRight" });
  fireEvent.keyDown(grip, { key: "ArrowUp", shiftKey: true });
  fireEvent.keyDown(grip, { key: "ArrowDown", altKey: true });
  view.unmount();
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("unavailable"); });
  render(component);
  expect(rail().parentElement).toHaveAttribute("data-side", "right");
  expect(rail().style.getPropertyValue("--rail-y")).toBe("0.25");
  fireEvent.click(button("Move floating toolbar"));
  expect(rail().parentElement).toHaveAttribute("data-side", "left");
  fireEvent.keyDown(button("Move floating toolbar"), { key: "Home" });
  expect(rail().style.getPropertyValue("--rail-y")).toBe("0.5");
});

it("preserves ordinary button clicks when pointer capture is unavailable", async () => {
  const props = actions();
  const user = userEvent.setup();
  render(<GlassRail {...props} page="new" sidebarVisible={false} searchOpen={false} />);
  const target = button("Browse history");
  Object.defineProperty(target, "setPointerCapture", { value: undefined });
  await user.click(target);
  expect(props.onHistory).toHaveBeenCalledOnce();
  expect(rail()).not.toHaveAttribute("data-dragging");
});

it("keeps the full-size dock position while the compact native window owns movement", async () => {
  const props = actions();
  const user = userEvent.setup();
  const saved = JSON.stringify({ side: "right", y: .75 });
  localStorage.setItem(glassRailKey, saved);
  const view = render(<GlassRail {...props} compact page="new" sidebarVisible={false} searchOpen={false} />);
  expect(screen.queryByRole("button", { name: "Move floating toolbar" })).toBeNull();
  const target = button("Browse history");
  target.setPointerCapture = vi.fn();
  fireEvent.pointerDown(target, { pointerId: 1, button: 0, clientX: 12, clientY: 70 });
  fireEvent.pointerUp(target, { pointerId: 1, button: 0, clientX: 72, clientY: 93 });
  expect(target.setPointerCapture).not.toHaveBeenCalled();
  await user.click(target);
  expect(props.onHistory).toHaveBeenCalledOnce();
  view.rerender(<GlassRail {...props} page="history" sidebarVisible={false} searchOpen={false} />);
  expect(button("Move floating toolbar")).toBeInTheDocument();
  expect(localStorage.getItem(glassRailKey)).toBe(saved);
  expect(rail().parentElement).toHaveAttribute("data-side", "right");
  expect(rail().style.getPropertyValue("--rail-y")).toBe("0.75");
});
