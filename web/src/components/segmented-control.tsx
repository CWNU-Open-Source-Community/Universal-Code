import { useLayoutEffect, useRef, type ComponentPropsWithRef } from "react";
import "./segmented-control.css";

type Box = { left: number; top: number; width: number; height: number };

function measure(item: HTMLElement, group: HTMLElement): Box {
  const rect = item.getBoundingClientRect();
  const origin = group.getBoundingClientRect();
  return {
    left: rect.left - origin.left - group.clientLeft + group.scrollLeft,
    top: rect.top - origin.top - group.clientTop + group.scrollTop,
    width: rect.width,
    height: rect.height,
  };
}

function frame({ left, top, width, height }: Box) {
  return { left: left + "px", top: top + "px", width: width + "px", height: height + "px" };
}

// Move the two edges independently. Keep the leading edge at its destination
// while the trailing edge contracts and springs back by a couple of pixels.
function stretch(from: Box, to: Box) {
  const vertical = Math.abs(to.top - from.top) >= Math.min(from.height, to.height) / 2;
  const start = vertical ? "top" : "left";
  const size = vertical ? "height" : "width";
  const distance = to[start] - from[start] + (to[size] - from[size]) / 2;
  const kick = Math.sign(distance) * Math.min(2.5, Math.abs(distance) * .04, to[size] * .08);
  const pose = (offset: number, lead: number, trail: number, rebound = 0) => {
    const mix = (a: number, b: number, t: number) => a + (b - a) * t;
    const progress = (lead + trail) / 2;
    const box = {
      left: mix(from.left, to.left, progress), top: mix(from.top, to.top, progress),
      width: mix(from.width, to.width, progress), height: mix(from.height, to.height, progress),
    };
    const forward = distance > 0;
    const near = mix(from[start], to[start], forward ? trail : lead) + (forward ? kick * rebound : 0);
    const far = mix(from[start] + from[size], to[start] + to[size], forward ? lead : trail) + (forward ? 0 : kick * rebound);
    box[start] = near;
    box[size] = far - near;
    return { ...frame(box), offset };
  };
  return [
    pose(0, 0, 0), pose(.15, .24, 0), pose(.32, .76, .24), pose(.48, .97, .65),
    pose(.62, 1, .94), pose(.73, 1, 1, 1), pose(.87, 1, 1, -.32), pose(1, 1, 1),
  ];
}

// The existing buttons own selection, focus and keyboard behavior. Only the
// decorative surface moves, including when interrupted by another selection.
type SegmentedControlProps = ComponentPropsWithRef<"div"> & {
  // Scrollable tab strips group each tab with its close button. Browser
  // tabs can be portalled into the same strip independently of its render.
  tabStrip?: boolean;
};

export function SegmentedControl({ children, className = "", tabStrip = false, ...props }: SegmentedControlProps) {
  const marker = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const element = marker.current!;
    const group = element.parentElement!;
    const items = tabStrip ? "[data-active]" : ":scope > button";
    const selected = tabStrip ? '[data-active="true"]' : ':scope > button:is([aria-pressed="true"], [aria-selected="true"])';
    const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)");
    let active: HTMLElement | null = null;
    let destination: Box | undefined;
    let motion: Animation | undefined;
    const stop = () => {
      motion?.cancel();
      motion = undefined;
      group.removeAttribute("data-stretching");
    };
    const align = () => {
      const target = group.querySelector<HTMLElement>(selected);
      const next = target && measure(target, group);
      if (!target || !next?.width || !next.height) {
        stop();
        active = null;
        destination = undefined;
        group.removeAttribute("data-selection");
        return;
      }
      // Reveal the full tab without scrolling an ancestor or changing focus.
      if (tabStrip) {
        const right = next.left + next.width;
        if (next.left < group.scrollLeft) group.scrollLeft = Math.floor(next.left);
        else if (right > group.scrollLeft + group.clientWidth) group.scrollLeft = Math.ceil(right - group.clientWidth);
      }
      // Size notifications may arrive in the same frame as the selection.
      if (active === target && destination?.left === next.left && destination.top === next.top &&
        destination.width === next.width && destination.height === next.height) return;
      const previous = active?.isConnected && active !== target && !reduced?.matches && typeof element.animate === "function"
        ? measure(element, group) : null;
      stop();
      Object.assign(element.style, frame(next));
      group.setAttribute("data-selection", "");
      active = target;
      destination = next;
      if (previous?.width) {
        group.setAttribute("data-stretching", "");
        motion = element.animate(stretch(previous, next), { duration: 320 });
        motion.onfinish = (event) => { if (event.target === motion) stop(); };
      }
    };
    const sizes = typeof ResizeObserver !== "undefined" ? new ResizeObserver(align) : null;
    const observeSizes = () => {
      sizes?.disconnect();
      sizes?.observe(group);
      if (sizes) for (const item of group.querySelectorAll(items)) sizes.observe(item);
    };
    const changes = new MutationObserver((records) => {
      if (records.some((r) => r.type === "childList" && (tabStrip || r.target === group))) observeSizes();
      if (tabStrip || records.some((r) => r.target === group || r.target.parentNode === group)) align();
    });
    changes.observe(group, {
      childList: true, subtree: true, attributeFilter: tabStrip ? ["data-active"] : ["aria-pressed", "aria-selected"],
    });
    reduced?.addEventListener?.("change", stop);
    observeSizes();
    align();
    return () => {
      stop();
      changes.disconnect();
      sizes?.disconnect();
      reduced?.removeEventListener?.("change", stop);
    };
  }, [tabStrip]);
  return <div {...props} className={("uc-segments " + className).trim()}>
    <span aria-hidden="true" ref={marker} className="uc-selection" />
    {children}
  </div>;
}
