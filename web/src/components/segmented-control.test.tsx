import { createRef } from "react";
import { render, screen } from "@testing-library/react";
import { SegmentedControl } from "./segmented-control";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

type Pose = { left: string; top: string; width: string; height: string; offset: number };
const left = (pose: Pose) => parseFloat(pose.left);
const right = (pose: Pose) => left(pose) + parseFloat(pose.width);

function setup(selected = 0) {
  const group = createRef<HTMLDivElement>();
  const view = (value: number) => <SegmentedControl ref={group} role="group" aria-label="Status">
    <button type="button" aria-pressed={value === 0}>All</button>
    <button type="button" aria-pressed={value === 1}>Running</button>
    <button type="button" aria-pressed={value === 2}>Awaiting approval</button>
    <button type="button">Refresh</button>
  </SegmentedControl>;
  let interrupted: DOMRect | undefined;
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    if (this.matches(".uc-selection") && interrupted) return interrupted;
    if (this.tagName === "BUTTON") {
      const index = this.textContent === "All" ? 0 : this.textContent === "Running" ? 1 : 2;
      return new DOMRect(100 + [4, 64, 4][index], index === 2 ? 90 : 58, [58, 88, 148][index], 30);
    }
    const style = this.style;
    return new DOMRect(100 + (parseFloat(style.left) || 0), 50 + (parseFloat(style.top) || 0),
      parseFloat(style.width) || 160, parseFloat(style.height) || 78);
  });
  const { rerender, unmount } = render(view(selected));
  const marker = group.current!.querySelector<HTMLElement>(".uc-selection")!;
  const cancel = vi.fn();
  const animate = vi.fn((_frames: Pose[]) => ({ cancel }));
  Object.defineProperty(marker, "animate", { value: animate });
  return {
    group, marker, animate, cancel, unmount,
    async switchTo(value: number, at?: DOMRect) {
      interrupted = at;
      rerender(view(value));
      await Promise.resolve();
      return animate.mock.lastCall?.[0];
    },
  };
}

it("stretches a single surface in either direction and rebounds just inside the destination", async () => {
  const { group, marker, switchTo } = setup();
  const first = screen.getByRole("button", { name: "All" });
  expect(group.current).toBe(screen.getByRole("group"));
  expect(marker).toHaveAttribute("aria-hidden", "true");
  expect(marker.style.left).toBe("4px");
  first.focus();
  const forward = (await switchTo(1))!;
  expect(left(forward[1])).toBe(left(forward[0]));
  expect(right(forward[1])).toBeGreaterThan(right(forward[0]));
  expect(Math.max(...forward.map(left))).toBeGreaterThan(64);
  expect(left(forward.at(-1)!)).toBe(64);
  expect(right(forward.at(-1)!)).toBe(152);
  const back = (await switchTo(0))!;
  expect(left(back[1])).toBeLessThan(left(back[0]));
  expect(right(back[1])).toBe(right(back[0]));
  expect(Math.min(...back.map(right))).toBeLessThan(62);
  expect(right(back.at(-1)!)).toBe(62);
  expect(group.current!.querySelectorAll(".uc-selection")).toHaveLength(1);
  expect(group.current!.querySelector(".uc-selection")).toBe(marker);
  expect(first).toHaveFocus();
  expect(first.style.transform).toBe("");
});

it("can reverse mid-flight, stretch into another row, and clear an optional selection", async () => {
  const { group, marker, switchTo, cancel, animate, unmount } = setup();
  await switchTo(1);
  const reverse = (await switchTo(0, new DOMRect(119, 58, 111, 30)))!;
  expect(cancel).toHaveBeenCalledOnce();
  expect(reverse[0]).toMatchObject({ left: "19px", width: "111px" });
  const down = (await switchTo(2))!;
  expect(down[1].top).toBe(down[0].top);
  expect(parseFloat(down[1].height)).toBeGreaterThan(30);
  expect(marker.style.top).toBe("40px");
  await switchTo(-1);
  expect(group.current).not.toHaveAttribute("data-selection");
  expect(group.current).not.toHaveAttribute("data-stretching");
  await switchTo(1);
  expect(animate).toHaveBeenCalledTimes(3);
  expect(marker.style.left).toBe("64px");
  await switchTo(0);
  unmount();
  expect(cancel).toHaveBeenCalledTimes(4);
});

it("moves immediately without a stretch when reduced motion is requested", async () => {
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  const { group, marker, switchTo, animate } = setup();
  await switchTo(1);
  expect(animate).not.toHaveBeenCalled();
  expect(marker.style.left).toBe("64px");
  expect(marker.style.width).toBe("88px");
  expect(group.current).not.toHaveAttribute("data-stretching");
});

it("includes the close control in a tab, reveals the full target and follows portalled tab updates", async () => {
  const view = render(<SegmentedControl tabStrip role="tablist">
    <div data-active="true"><button role="tab" aria-selected="true">Notes</button><button>Close notes</button></div>
    <div data-portal="" />
  </SegmentedControl>);
  const list = screen.getByRole("tablist");
  const start = screen.getByRole("tab").parentElement!;
  const marker = list.querySelector<HTMLElement>(".uc-selection")!;
  const next = document.createElement("div");
  next.innerHTML = '<button role="tab" aria-selected="false">Browser</button><button>Close browser</button>';
  next.dataset.active = "false";
  Object.defineProperty(list, "clientWidth", { value: 180 });
  vi.spyOn(start, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 128, 32));
  vi.spyOn(next, "getBoundingClientRect").mockReturnValue(new DOMRect(132, 0, 120, 32));
  list.querySelector("[data-portal]")!.append(next);
  await Promise.resolve();
  expect(marker.style.width).toBe("128px");
  start.dataset.active = "false";
  next.dataset.active = "true";
  await Promise.resolve();
  expect(list.scrollLeft).toBe(72);
  expect(marker.style.width).toBe("120px");
  expect(marker.style.left).toBe("132px");
  next.remove();
  await Promise.resolve();
  expect(list).not.toHaveAttribute("data-selection");
  view.unmount();
});
