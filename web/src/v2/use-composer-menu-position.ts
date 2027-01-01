import { useLayoutEffect, type RefObject } from "react";

export function useComposerMenuPosition(menuRef: RefObject<HTMLElement | null>, open: boolean) {
  useLayoutEffect(() => {
    const menu = menuRef.current;
    if (!open || !menu) return;
    // The composer is centered on a new thread and bottom-aligned in a conversation.
    // Its footer becomes the positioning parent at compact widths.
    const surface = menu.closest(".v2-product-surface");
    const composer = menu.closest(".v2-composer-dock");
    const position = () => {
      const anchor = menu.offsetParent?.getBoundingClientRect();
      if (!anchor) return;
      const bounds = surface?.getBoundingClientRect();
      const above = anchor.top - Math.max(0, bounds?.top ?? 0);
      const below = Math.min(window.innerHeight, bounds?.bottom ?? window.innerHeight) - anchor.bottom;
      const flip = above < 190 && below > above;
      menu.toggleAttribute("data-below", flip);
      // Allow for the trigger gap, edge inset and the popover's own border.
      const border = menu.offsetHeight - menu.clientHeight;
      const room = (flip ? below : above) - 16 - border;
      menu.style.setProperty("--v2-menu-room", `${Math.max(0, room)}px`);
      // A shorter menu can scroll its focused choice out of view without a focus event.
      const choice = document.activeElement;
      if (choice?.parentElement === menu && menu.scrollHeight > menu.clientHeight) {
        choice.scrollIntoView?.({ block: "nearest", inline: "nearest" });
      }
    };
    position();
    const observer = typeof ResizeObserver === "function" ? new ResizeObserver(position) : null;
    if (composer) observer?.observe(composer);
    if (surface) observer?.observe(surface);
    const scroller = menu.closest(".v2-new-conversation");
    scroller?.addEventListener("scroll", position);
    window.addEventListener("resize", position);
    return () => {
      observer?.disconnect();
      scroller?.removeEventListener("scroll", position);
      window.removeEventListener("resize", position);
    };
  }, [menuRef, open]);
}
