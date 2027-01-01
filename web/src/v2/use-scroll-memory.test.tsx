import { useRef } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LocaleProvider, useLocale } from "../lib/locale";
import { useConnectionStore } from "../state/connection";
import {
  MAX_SCROLL_MEMORY_THREADS,
  readPersistedScrollMemoryMap,
  readPersistedThreadScrollMemory,
  scrollMemoryQueryKey,
  scrollMemoryStorageKey,
  useV2ScrollMemory,
  writePersistedThreadScrollMemory,
  type ScrollMemoryEntryLike,
} from "./use-scroll-memory";

interface TestHarnessProps {
  threadID: string;
  entries: ScrollMemoryEntryLike[];
  ready?: boolean;
  revision?: unknown;
  scope?: string;
  isPaginatingOlder?: () => boolean;
  onController?: (controller: ReturnType<typeof useV2ScrollMemory>) => void;
  entryMetrics?: Record<string, { top: number; height: number }>;
  scrollMetrics: { scrollHeight: number; clientHeight: number; clientWidth?: number };
}

function ScrollMemoryTestHarness({
  threadID,
  entries,
  ready = true,
  revision,
  scope,
  isPaginatingOlder,
  onController,
  entryMetrics,
  scrollMetrics,
}: TestHarnessProps) {
  const { t } = useLocale();
  const scrollRef = useRef<HTMLDivElement>(null);
  const memory = useV2ScrollMemory({
    threadID,
    scrollRef,
    entries,
    ready,
    revision,
    scope,
    isPaginatingOlder,
  });
  onController?.(memory);

  return (
    <div className="v2-conversation-viewport">
      <div
        className="v2-conversation-scroll"
        data-following={String(memory.following)}
        data-testid="scroller"
        onScroll={memory.onScroll}
        ref={(node) => {
          scrollRef.current = node;
          if (!node) return;
          let currentScrollTop = node.scrollTop;
          Object.defineProperties(node, {
            scrollHeight: {
              configurable: true,
              get: () => scrollMetrics.scrollHeight,
            },
            clientHeight: {
              configurable: true,
              get: () => scrollMetrics.clientHeight,
            },
            clientWidth: {
              configurable: true,
              get: () => scrollMetrics.clientWidth ?? 600,
            },
            scrollTop: {
              configurable: true,
              get: () => currentScrollTop,
              set: (next: number) => {
                const max = Math.max(0, scrollMetrics.scrollHeight - scrollMetrics.clientHeight);
                currentScrollTop = Math.max(0, Math.min(next, max));
              },
            },
          });
          node.getBoundingClientRect = () => ({
            top: 0,
            bottom: scrollMetrics.clientHeight,
            left: 0,
            right: 600,
            width: 600,
            height: scrollMetrics.clientHeight,
            x: 0,
            y: 0,
            toJSON: () => ({}),
          });
        }}
      >
        <div className="v2-conversation-content">
          <ol className="v2-narrative v2-conv-entries">
            {entries.map((entry) => (
              <li
                data-conv-entry-key={entry.id}
                key={entry.id}
                ref={(row) => {
                  if (!row || !entryMetrics?.[entry.id]) return;
                  row.getBoundingClientRect = () => {
                    const metric = entryMetrics[entry.id]!;
                    const scrollerTop = scrollRef.current?.scrollTop ?? 0;
                    const top = metric.top - scrollerTop;
                    return {
                      top,
                      bottom: top + metric.height,
                      left: 0,
                      right: 560,
                      width: 560,
                      height: metric.height,
                      x: 0,
                      y: top,
                      toJSON: () => ({}),
                    };
                  };
                }}
              >
                {entry.id}
              </li>
            ))}
          </ol>
        </div>
      </div>
      {memory.showScrollToBottom && (
        <button
          className={`v2-jump-latest${memory.isUnreadAnchored ? " has-unread" : ""}`}
          onClick={memory.jumpToBottom}
          type="button"
        >
          <span>{memory.isUnreadAnchored ? t("↓ 跳至最新", "↓ Jump to bottom") : t("↓ 回到底部", "↓ Scroll to bottom")}</span>
          {memory.unreadCount > 0 && (
            <span className="v2-jump-latest-badge" data-testid="scroll-unread-badge">
              {memory.unreadCount}
            </span>
          )}
        </button>
      )}
    </div>
  );
}

describe("useV2ScrollMemory", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useConnectionStore.getState().disconnect();
  });

  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useConnectionStore.getState().disconnect();
    vi.unstubAllGlobals();
  });

  it("persists mid-thread scroll position across unmount/remount and hydrates from data_store_id localStorage on reload", () => {
    useConnectionStore.getState().setHealth({
      status: "ok",
      data_store_id: "store-alpha",
    } as Parameters<ReturnType<typeof useConnectionStore.getState>["setHealth"]>[0]);

    const entries: ScrollMemoryEntryLike[] = [
      { id: "u-1", kind: "user" },
      { id: "a-1", kind: "assistant" },
      { id: "u-2", kind: "user" },
      { id: "a-2", kind: "assistant" },
    ];
    const entryMetrics = {
      "u-1": { top: 0, height: 120 },
      "a-1": { top: 120, height: 480 },
      "u-2": { top: 600, height: 120 },
      "a-2": { top: 720, height: 900 },
    };
    const scrollMetrics = { scrollHeight: 1620, clientHeight: 400 };
    const firstClient = new QueryClient();

    const firstMount = render(
      <LocaleProvider>
        <QueryClientProvider client={firstClient}>
          <ScrollMemoryTestHarness
            entries={entries}
            entryMetrics={entryMetrics}
            scrollMetrics={scrollMetrics}
            threadID="thread-1"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    // Initial mount follows latest at bottom (1620 - 400 = 1220).
    expect(scroller.scrollTop).toBe(1220);

    // User scrolls up to read entry u-2 (scrollTop = 620 -> u-2 top is -20px relative to viewport).
    scroller.scrollTop = 620;
    fireEvent.scroll(scroller);

    expect(scroller).toHaveAttribute("data-following", "false");
    expect(screen.getByRole("button", { name: "↓ 回到底部" })).toBeInTheDocument();

    const cached = firstClient.getQueryData(scrollMemoryQueryKey("store-alpha", "thread-1"));
    expect(cached).toMatchObject({
      top: 620,
      following: false,
      anchorKey: "u-2",
      anchorOffset: -20,
      seenEntryCount: 4,
    });

    const stored = readPersistedThreadScrollMemory("store-alpha", "thread-1");
    expect(stored).toMatchObject({
      top: 620,
      following: false,
      anchorKey: "u-2",
      anchorOffset: -20,
      seenEntryCount: 4,
    });
    expect(window.localStorage.getItem(scrollMemoryStorageKey("store-beta"))).toBeNull();

    // Unmount and simulate an earlier entry expanding by +150px before remounting in a brand-new QueryClient (browser reload).
    firstMount.unmount();

    const reloadedMetrics = {
      "u-1": { top: 0, height: 270 },
      "a-1": { top: 270, height: 480 },
      "u-2": { top: 750, height: 120 },
      "a-2": { top: 870, height: 900 },
    };
    const reloadedScrollMetrics = { scrollHeight: 1770, clientHeight: 400 };
    const reloadedClient = new QueryClient();

    render(
      <LocaleProvider>
        <QueryClientProvider client={reloadedClient}>
          <ScrollMemoryTestHarness
            entries={entries}
            entryMetrics={reloadedMetrics}
            scrollMetrics={reloadedScrollMetrics}
            threadID="thread-1"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const remountedScroller = screen.getByTestId("scroller");
    // Restores by anchorKey ("u-2" at 750) - anchorOffset (-20) = 770 rather than stale top 620!
    expect(remountedScroller.scrollTop).toBe(770);
    expect(remountedScroller).toHaveAttribute("data-following", "false");
  });

  it("enforces bounded LRU eviction in localStorage while preserving the most recent threads", () => {
    const scope = "lru-scope";
    for (let index = 1; index <= MAX_SCROLL_MEMORY_THREADS + 12; index++) {
      writePersistedThreadScrollMemory(scope, `thread-${index}`, {
        top: index * 10,
        following: false,
        anchorKey: `entry-${index}`,
        anchorOffset: 0,
        seenEntryCount: index,
        updatedAt: index * 1_000,
      });
    }

    const map = readPersistedScrollMemoryMap(scope);
    const keys = Object.keys(map);
    expect(keys).toHaveLength(MAX_SCROLL_MEMORY_THREADS);
    expect(map["thread-1"]).toBeUndefined();
    expect(map["thread-12"]).toBeUndefined();
    expect(map["thread-13"]).toBeDefined();
    expect(map[`thread-${MAX_SCROLL_MEMORY_THREADS + 12}`]).toBeDefined();
  });

  it("guards onScroll and ResizeObserver against transient layout clamps so following=false never flips to true", () => {
    const resizeCallbacks = new Set<() => void>();
    vi.stubGlobal("ResizeObserver", class {
      private trigger: () => void;
      constructor(callback: ResizeObserverCallback) {
        this.trigger = () => callback([], this as unknown as ResizeObserver);
        resizeCallbacks.add(this.trigger);
      }
      observe() {}
      disconnect() {
        resizeCallbacks.delete(this.trigger);
      }
    });

    const entries: ScrollMemoryEntryLike[] = [
      { id: "u-1", kind: "user" },
      { id: "a-1", kind: "assistant" },
      { id: "u-2", kind: "user" },
      { id: "a-2", kind: "assistant" },
    ];
    const scrollMetrics = { scrollHeight: 2200, clientHeight: 500 };
    const queryClient = new QueryClient();

    const ui = render(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={entries}
            scope="clamp-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-a"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    scroller.scrollTop = 850;
    fireEvent.scroll(scroller);
    expect(scroller).toHaveAttribute("data-following", "false");

    // Switch to thread-b.
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={entries}
            scope="clamp-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-b"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    // Switch back to thread-a BEFORE full content height has settled (clamped to 500 - 500 = 0, distance 0 <= 48!).
    scrollMetrics.scrollHeight = 500;
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={entries}
            scope="clamp-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-a"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    // Transient clamped scroll event fires at scrollTop=0 (0px from bottom).
    fireEvent.scroll(scroller);
    expect(scroller).toHaveAttribute("data-following", "false");
    expect(readPersistedThreadScrollMemory("clamp-scope", "thread-a")?.following).toBe(false);

    // Now layout finishes expanding to 2200px and ResizeObserver fires:
    // instead of yanking to 1700 (bottom), it restores the saved 850px reading position!
    act(() => {
      scrollMetrics.scrollHeight = 2200;
      resizeCallbacks.forEach((cb) => cb());
    });

    expect(scroller.scrollTop).toBe(850);
    expect(scroller).toHaveAttribute("data-following", "false");
  });

  it("anchors at the start of unread background replies overflowing >70% viewport and clears unread badge on jump", () => {
    const initialEntries: ScrollMemoryEntryLike[] = [
      { id: "u-1", kind: "user" },
      { id: "a-1", kind: "assistant" },
    ];
    const initialMetrics: Record<string, { top: number; height: number }> = {
      "u-1": { top: 0, height: 90 },
      "a-1": { top: 90, height: 310 },
    };
    const scrollMetrics = { scrollHeight: 400, clientHeight: 500 };
    const queryClient = new QueryClient();

    const ui = render(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={initialEntries}
            entryMetrics={initialMetrics}
            scope="unread-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-bg"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    expect(scroller).toHaveAttribute("data-following", "true");
    expect(readPersistedThreadScrollMemory("unread-scope", "thread-bg")).toMatchObject({
      following: true,
      seenEntryCount: 2,
    });

    // User switches to thread-other while thread-bg finishes a long background reply.
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[{ id: "other-u", kind: "user" }]}
            scope="unread-scope"
            scrollMetrics={{ scrollHeight: 200, clientHeight: 500 }}
            threadID="thread-other"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    // 3 new entries arrive in thread-bg totaling 980px (> 0.7 * 500 = 350px).
    const updatedEntries: ScrollMemoryEntryLike[] = [
      ...initialEntries,
      { id: "u-2", kind: "user" },
      { id: "act-2", kind: "activity" },
      { id: "a-2", kind: "assistant" },
    ];
    const updatedMetrics: Record<string, { top: number; height: number }> = {
      ...initialMetrics,
      "u-2": { top: 400, height: 100 },
      "act-2": { top: 500, height: 120 },
      "a-2": { top: 620, height: 760 },
    };
    scrollMetrics.scrollHeight = 1380;

    // Switch back to thread-bg.
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={updatedEntries}
            entryMetrics={updatedMetrics}
            scope="unread-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-bg"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    // Anchored at the start of u-2 (top = 400), NOT yanked to bottom (880)!
    expect(scroller.scrollTop).toBe(400);
    expect(scroller).toHaveAttribute("data-following", "false");

    const jumpPill = screen.getByRole("button", { name: /↓ 跳至最新/u });
    expect(jumpPill).toBeVisible();
    expect(screen.getByTestId("scroll-unread-badge")).toHaveTextContent("3");

    // Clicking the floating pill jumps to bottom and clears unread state.
    fireEvent.click(jumpPill);
    expect(scroller.scrollTop).toBe(880);
    expect(scroller).toHaveAttribute("data-following", "true");
    expect(screen.queryByRole("button", { name: /↓ 跳至最新/u })).not.toBeInTheDocument();
    expect(readPersistedThreadScrollMemory("unread-scope", "thread-bg")).toMatchObject({
      top: 880,
      following: true,
      seenEntryCount: 5,
    });
  });

  it("anchors at the preceding user prompt when only the assistant reply arrived in background, and keeps short replies following", () => {
    const entriesBeforeReply: ScrollMemoryEntryLike[] = [
      { id: "u-1", kind: "user" },
      { id: "a-1", kind: "assistant" },
      { id: "u-2", kind: "user" },
    ];
    const metrics: Record<string, { top: number; height: number }> = {
      "u-1": { top: 0, height: 80 },
      "a-1": { top: 80, height: 240 },
      "u-2": { top: 320, height: 90 },
    };
    const scrollMetrics = { scrollHeight: 410, clientHeight: 500 };
    const queryClient = new QueryClient();

    const ui = render(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={entriesBeforeReply}
            entryMetrics={metrics}
            scope="prompt-anchor-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-prompt"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    // Switch away, then add a short assistant reply (200px <= 0.7 * 500 = 350px) in thread-short,
    // and a long assistant reply (620px > 350px) in thread-prompt.
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[{ id: "s-u1", kind: "user" }]}
            entryMetrics={{ "s-u1": { top: 0, height: 80 } }}
            scope="prompt-anchor-scope"
            scrollMetrics={{ scrollHeight: 80, clientHeight: 500 }}
            threadID="thread-short"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    metrics["a-2"] = { top: 410, height: 620 };
    scrollMetrics.scrollHeight = 1030;
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[...entriesBeforeReply, { id: "a-2", kind: "assistant" }]}
            entryMetrics={metrics}
            scope="prompt-anchor-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-prompt"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    // Preceding user prompt u-2 starts at top=320, so the reader sees both their prompt and the reply start.
    expect(scroller.scrollTop).toBe(320);
    expect(scroller).toHaveAttribute("data-following", "false");
    expect(screen.getByTestId("scroll-unread-badge")).toHaveTextContent("1");

    // Switch back to thread-short where only a short 200px reply arrived: stays following at bottom!
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[{ id: "s-u1", kind: "user" }, { id: "s-a1", kind: "assistant" }]}
            entryMetrics={{
              "s-u1": { top: 0, height: 80 },
              "s-a1": { top: 80, height: 200 },
            }}
            scope="prompt-anchor-scope"
            scrollMetrics={{ scrollHeight: 280, clientHeight: 500 }}
            threadID="thread-short"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    expect(scroller).toHaveAttribute("data-following", "true");
    expect(screen.queryByTestId("scroll-unread-badge")).not.toBeInTheDocument();
  });

  it("shows localized Scroll to bottom pill immediately when !following (>48px) with zero dead zone, and surfaces intra-entry streaming growth", () => {
    window.localStorage.setItem("universal-code.locale.v1", "en-US");
    const scrollMetrics = { scrollHeight: 2000, clientHeight: 500 };
    const queryClient = new QueryClient();

    const ui = render(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[{ id: "u-1", kind: "user" }, { id: "a-1", kind: "assistant" }]}
            revision="r1"
            scope="threshold-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-en"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    // Distance from bottom = 2000 - 500 - 1460 = 40px (<= 48px -> following stays true, pill stays hidden).
    scroller.scrollTop = 1460;
    fireEvent.scroll(scroller);
    expect(scroller).toHaveAttribute("data-following", "true");
    expect(screen.queryByRole("button", { name: /Scroll to bottom/i })).not.toBeInTheDocument();

    // Distance from bottom = 2000 - 500 - 1400 = 100px (> 48px -> !following, pill appears immediately with zero dead zone!).
    scroller.scrollTop = 1400;
    fireEvent.scroll(scroller);
    expect(scroller).toHaveAttribute("data-following", "false");
    expect(screen.getByRole("button", { name: "↓ Scroll to bottom" })).toBeVisible();

    // Streaming appends text inside existing a-1 without changing entries.length -> switches to Jump to bottom.
    scrollMetrics.scrollHeight = 2320;
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[{ id: "u-1", kind: "user" }, { id: "a-1", kind: "assistant" }]}
            revision="r2"
            scope="threshold-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-en"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );
    expect(screen.getByRole("button", { name: "↓ Jump to bottom" })).toBeVisible();
  });

  it("does not miscount prepended older transcript pages as unread messages while tracking lastSeenTailID", () => {
    window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
    const initialEntries: ScrollMemoryEntryLike[] = [
      { id: "u-10", kind: "user" },
      { id: "a-10", kind: "assistant" },
      { id: "u-11", kind: "user" },
      { id: "a-11", kind: "assistant" },
    ];
    const scrollMetrics = { scrollHeight: 1600, clientHeight: 400 };
    let paginating = false;
    let controller: ReturnType<typeof useV2ScrollMemory> | undefined;
    const queryClient = new QueryClient();

    const ui = render(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={initialEntries}
            isPaginatingOlder={() => paginating}
            onController={(ctrl) => { controller = ctrl; }}
            scope="paginate-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-paginate"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    const scroller = screen.getByTestId("scroller");
    // User scrolls near top to read history (tail "a-11" was already seen).
    scroller.scrollTop = 40;
    fireEvent.scroll(scroller);
    expect(scroller).toHaveAttribute("data-following", "false");
    expect(screen.queryByTestId("scroll-unread-badge")).not.toBeInTheDocument();
    expect(readPersistedThreadScrollMemory("paginate-scope", "thread-paginate")?.lastSeenTailID).toBe("a-11");

    // Older history page prepends 6 older entries at index 0.
    const olderPrepended: ScrollMemoryEntryLike[] = [
      { id: "u-7", kind: "user" },
      { id: "a-7", kind: "assistant" },
      { id: "u-8", kind: "user" },
      { id: "a-8", kind: "assistant" },
      { id: "u-9", kind: "user" },
      { id: "a-9", kind: "assistant" },
      ...initialEntries,
    ];
    paginating = true;
    scrollMetrics.scrollHeight = 2500;
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={olderPrepended}
            isPaginatingOlder={() => paginating}
            onController={(ctrl) => { controller = ctrl; }}
            scope="paginate-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-paginate"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );

    act(() => {
      scroller.scrollTop = 940;
      paginating = false;
      controller?.recordProgrammaticScroll(940, false);
    });

    // Next render after pagination finishes must NOT show a false unread badge!
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={olderPrepended}
            isPaginatingOlder={() => paginating}
            onController={(ctrl) => { controller = ctrl; }}
            revision="post-paginate"
            scope="paginate-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-paginate"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );
    expect(screen.queryByTestId("scroll-unread-badge")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "↓ 回到底部" })).toBeVisible();

    // Now 2 genuinely new entries arrive at the tail -> unread badge accurately shows 2 (not 8!).
    scrollMetrics.scrollHeight = 2900;
    ui.rerender(
      <LocaleProvider>
        <QueryClientProvider client={queryClient}>
          <ScrollMemoryTestHarness
            entries={[...olderPrepended, { id: "u-12", kind: "user" }, { id: "a-12", kind: "assistant" }]}
            isPaginatingOlder={() => paginating}
            onController={(ctrl) => { controller = ctrl; }}
            revision="new-tail"
            scope="paginate-scope"
            scrollMetrics={scrollMetrics}
            threadID="thread-paginate"
          />
        </QueryClientProvider>
      </LocaleProvider>,
    );
    expect(screen.getByTestId("scroll-unread-badge")).toHaveTextContent("2");
  });

  function observeResize() {
    let resize!: () => void;
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { resize = callback; }
      observe() {}
      disconnect() {}
    });
    return () => resize();
  }

  it.each([
    ["expand", 2050, false],
    ["expand near end", 2050, false],
    ["scroll up", 1827, false],
    ["scroll to end", 2480, true],
    ["jump to latest", 2480, true],
  ] as const)(
    "keeps the reading position when a live answer becomes a shorter saved preview (%s)", (action, top, following) => {
      const resize = observeResize();
      const metrics = { scrollHeight: 2800, clientHeight: 540, clientWidth: 960 };
      render(<LocaleProvider>
        <QueryClientProvider client={new QueryClient()}>
          <ScrollMemoryTestHarness entries={[{ id: "answer", kind: "assistant" }]} scope="preview" threadID="thread"
            scrollMetrics={metrics} />
        </QueryClientProvider>
      </LocaleProvider>);
      const scroller = screen.getByTestId("scroller");
      const scroll = (offset: number) => { scroller.scrollTop = offset; fireEvent.scroll(scroller); };
      scroll(2050);

      // The saved answer arrives and the running status disappears a frame later.
      metrics.scrollHeight = 2400;
      scroll(scroller.scrollTop);
      act(() => resize());
      metrics.clientHeight = 570;
      scroller.scrollTop = metrics.scrollHeight - metrics.clientHeight;
      act(() => resize());
      fireEvent.scroll(scroller);
      expect(scroller.scrollTop).toBe(1830);
      expect(scroller).toHaveAttribute("data-following", "false");
      expect(readPersistedThreadScrollMemory("preview", "thread")).toMatchObject({ top: 2050, following: false });

      // A taller composer makes the old offset reachable without restoring the missing text.
      metrics.clientHeight = 320;
      act(() => resize());
      fireEvent.scroll(scroller);
      expect(scroller.scrollTop).toBe(1830);
      expect(scroller).toHaveAttribute("data-following", "false");
      expect(readPersistedThreadScrollMemory("preview", "thread")).toMatchObject({ top: 2050, following: false });
      if (action === "scroll up") scroll(1827);
      if (action === "scroll to end") scroll(metrics.scrollHeight);
      if (action === "jump to latest") fireEvent.click(screen.getByRole("button"));

      fireEvent.pointerDown(scroller);
      if (action === "expand near end") metrics.clientHeight = 730;
      metrics.scrollHeight = 2800;
      act(() => resize());
      fireEvent.scroll(scroller);
      expect(scroller.scrollTop).toBe(top);
      expect(scroller).toHaveAttribute("data-following", String(following));
    },
  );

  it.each(["scroll first", "resize first", "animated resize", "delayed layout", "restored", "manual scroll", "jump to latest"])(
    "keeps a reader off the live tail when widening clamps the transcript (%s)", async (action) => {
      const resize = observeResize();
      const metrics = { scrollHeight: 2200, clientHeight: 500, clientWidth: 600 };
      const entries = [{ id: "answer", kind: "assistant" }];
      const entryMetrics = { answer: { top: 1000, height: 1000 } };
      const client = new QueryClient();
      if (action === "restored") {
        writePersistedThreadScrollMemory("reflow", "thread", {
          top: 1250, following: false, anchorKey: "answer", anchorOffset: 0, seenEntryCount: 1, updatedAt: Date.now(),
        });
      }
      let controller!: ReturnType<typeof useV2ScrollMemory>;
      render(<LocaleProvider>
        <QueryClientProvider client={client}>
          <ScrollMemoryTestHarness entries={entries} scope="reflow" threadID="thread"
            entryMetrics={entryMetrics} scrollMetrics={metrics} onController={current => { controller = current; }} />
        </QueryClientProvider>
      </LocaleProvider>);
      const scroller = screen.getByTestId("scroller");
      if (action === "restored") {
        // The anchor moves as the content above it finishes loading.
        expect(scroller.scrollTop).toBe(1000);
        entryMetrics.answer.top = 1250;
        await act(async () => {
          await new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done())));
        });
      } else {
        scroller.scrollTop = 1250;
        fireEvent.scroll(scroller);
      }
      expect(scroller.scrollTop).toBe(1250);

      // Closing a sidebar rewraps a long answer. The browser clamps to
      // the shorter document's end and dispatches a real scroll event.
      metrics.clientWidth = 850;
      metrics.scrollHeight = 1200;
      scroller.scrollTop = 700;
      if (action === "resize first") act(() => resize());
      fireEvent.scroll(scroller);
      act(() => resize());
      expect(controller.following).toBe(false);
      expect(readPersistedThreadScrollMemory("reflow", "thread")).toMatchObject({ top: 1250, following: false });

      if (action === "animated resize") {
        // The composer can shrink a frame after the sidebar animation.
        metrics.clientHeight += 20;
        scroller.scrollTop = 680;
        act(() => resize());
        fireEvent.scroll(scroller);
        expect(controller.following).toBe(false);
      }

      // A new chunk while the panel is hidden should not pull the reader down.
      metrics.scrollHeight += 250;
      act(() => resize());
      metrics.clientWidth--;
      act(() => resize());
      expect(scroller.scrollTop).toBe(action === "animated resize" ? 680 : 700);
      if (action === "manual scroll") {
        scroller.scrollTop = 480;
        fireEvent.scroll(scroller);
      } else if (action === "jump to latest") {
        act(() => controller.jumpToBottom());
      }
      metrics.clientWidth = 600;
      if (action === "delayed layout") {
        // The original width can return a frame before the text rewraps.
        act(() => resize());
        fireEvent.scroll(scroller);
        expect(controller.following).toBe(false);
        expect(scroller.scrollTop).toBe(700);
      }
      metrics.scrollHeight = 2450;
      act(() => resize());
      fireEvent.scroll(scroller);
      expect(scroller.scrollTop).toBe(action === "manual scroll" ? 480 : action === "jump to latest" ? 1950 : 1250);
      expect(controller.following).toBe(action === "jump to latest");
    },
  );

  const orders = ["scroll first", "resize first"] as const;
  type EventOrder = typeof orders[number];

  function reflowFixture() {
    const notify = observeResize();
    const metrics = { scrollHeight: 2200, clientHeight: 500, clientWidth: 600 };
    render(<LocaleProvider>
      <QueryClientProvider client={new QueryClient()}>
        <div className="v2-shell-body v2-sidebar-layout">
          <div className="v2-conversation-stage">
            <ScrollMemoryTestHarness entries={[{ id: "entry", kind: "assistant" }]} scope="geometry" threadID="thread"
              scrollMetrics={metrics} />
            <div className="v2-workbench-slot" />
          </div>
        </div>
      </QueryClientProvider>
    </LocaleProvider>);
    const scroller = screen.getByTestId("scroller");
    const scroll = (top: number) => { scroller.scrollTop = top; fireEvent.scroll(scroller); };
    const resize = (width: number, height: number, order?: EventOrder, beforeNotifications?: () => void) => {
      metrics.clientWidth = width;
      metrics.scrollHeight = height;
      scroller.scrollTop = scroller.scrollTop; // Apply the browser's new maximum before either notification.
      beforeNotifications?.();
      if (order === "scroll first") fireEvent.scroll(scroller);
      act(() => notify());
      if (order === "resize first") fireEvent.scroll(scroller);
    };
    scroll(1250);
    return { scroller, scroll, resize, metrics };
  }

  describe.each(orders)("reflow notifications: %s", order => {
    it.each([1, 3, 48, 49])("keeps a reader's %ipx upward movement after a clamp", delta => {
      const { scroller, scroll, resize } = reflowFixture();
      resize(950, 1200, order);
      expect(scroller.scrollTop).toBe(700);
      expect(scroller).toHaveAttribute("data-following", "false");

      fireEvent.wheel(scroller, { deltaY: -delta });
      scroll(700 - delta);
      fireEvent.scroll(scroller); // A repeated notification is not a new choice to follow.
      expect(scroller).toHaveAttribute("data-following", "false");
      expect(readPersistedThreadScrollMemory("geometry", "thread")).toMatchObject({ top: 700 - delta, following: false });
      resize(600, 2200, order);
      expect(scroller.scrollTop).toBe(700 - delta);
      expect(scroller).toHaveAttribute("data-following", "false");

      scroll(1700); // The reader can still deliberately follow the tail.
      expect(scroller).toHaveAttribute("data-following", "true");
      resize(600, 2350); // Content growth alone need not emit a scroll event.
      expect(scroller.scrollTop).toBe(1850);
      expect(scroller).toHaveAttribute("data-following", "true");
    });

    it.each([0, 1, 3, 48, 49].flatMap(delta => ["before", "after"].map(phase => [delta, phase] as const)))(
      "separates %ipx when a wheel arrives %s compositor motion but before either notification", (delta, phase) => {
        const { scroller, scroll, resize } = reflowFixture();
        resize(950, 1200, order, () => {
          // The browser has already clamped 1250 to 700. Its queued scroll/RO
          // notifications need not arrive before this wheel default action.
          if (delta) {
            const wheel = () => fireEvent.wheel(scroller.firstElementChild!, { deltaY: -1, deltaMode: delta === 48 ? 1 : 0 });
            if (phase === "before") wheel();
            scroller.scrollTop -= delta;
            if (phase === "after") wheel();
          }
        });
        const chosen = delta ? 700 - delta : 1250;
        expect(scroller).toHaveAttribute("data-following", "false");
        expect(readPersistedThreadScrollMemory("geometry", "thread")).toMatchObject({ top: chosen, following: false });
        resize(600, 2200, order);
        expect(scroller.scrollTop).toBe(chosen);
        scroll(1700);
        expect(scroller).toHaveAttribute("data-following", "true");
      },
    );

    it("does not turn a wheel without outer movement into a new position", () => {
      const { scroller, resize } = reflowFixture();
      resize(950, 1200, order, () => {
        fireEvent.wheel(scroller, { deltaY: -9, ctrlKey: true });
        fireEvent.wheel(scroller, { deltaX: 80, deltaY: 0 });
        fireEvent.wheel(scroller, { deltaY: -3 }); // The scroller did not move.
      });
      resize(600, 2200, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });

    it("does not claim an inner scroller's wheel or a zoom as outer reading intent", () => {
      const trial = (kind: "none" | "inner" | "zoom") => {
        const { scroller, resize } = reflowFixture();
        const child = document.createElement("div");
        child.style.overflowY = "auto";
        child.scrollTop = 20;
        scroller.firstElementChild!.appendChild(child);
        resize(950, 1200, order, () => {
          scroller.scrollTop = 697;
          if (kind !== "none") fireEvent.wheel(kind === "inner" ? child : scroller, { deltaY: -1, ctrlKey: kind === "zoom" });
        });
        const outcome = [scroller.scrollTop, scroller.getAttribute("data-following")];
        cleanup();
        window.localStorage.clear();
        return outcome;
      };
      const withoutOuterGesture = trial("none");
      expect(trial("inner")).toEqual(withoutOuterGesture);
      expect(trial("zoom")).toEqual(withoutOuterGesture);
    });

    it.each([0, 1])("adopts a readable steady layout with %ipx below the original offset", async margin => {
      const { scroller, resize } = reflowFixture();
      resize(600, 1750 + margin, order);
      await act(async () => {
        await new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done())));
      });
      fireEvent.scroll(scroller); // A delayed notification at the very same offset is not an explicit jump.
      expect(scroller).toHaveAttribute("data-following", "false");
      resize(950, 1200, order);
      resize(600, 1750 + margin, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });

    it.each([
      [".v2-sidebar-layout", "grid-template-columns", "transitionend"],
      [".v2-sidebar-layout", "grid-template-columns", "transitioncancel"],
      [".v2-workbench-slot", "flex-basis", "transitionend"],
    ] as const)(
      "ignores rounded 120Hz plateaus for %s / %s and samples on %s", (selector, property, endEvent) => {
        // Drive frames explicitly: the shell's real easing gives equal integer
        // widths on adjacent frames at 120 Hz, before the transition finishes.
        const callbacks = new Map<number, FrameRequestCallback>();
        let id = 0, now = 0;
        vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
          callbacks.set(++id, callback);
          return id;
        });
        vi.stubGlobal("cancelAnimationFrame", (key: number) => callbacks.delete(key));
        const frame = () => act(() => {
          now += 1000 / 120;
          const batch = [...callbacks];
          callbacks.clear();
          for (const [, callback] of batch) callback(now);
        });
        const { scroller, resize, metrics } = reflowFixture();
        const layoutFrame = (width: number, height: number) => {
          const changed = width !== metrics.clientWidth || height !== metrics.scrollHeight;
          metrics.clientWidth = width;
          metrics.scrollHeight = height;
          scroller.scrollTop = scroller.scrollTop;
          frame(); // An earlier observer's frame callback sees the current layout.
          if (changed) resize(width, height, order); // Rounded plateaus do not generate another RO.
        };
        const pane = document.querySelector(selector)!;
        const transition = (type: string) => {
          const event = new Event(type, { bubbles: true });
          Object.defineProperty(event, "propertyName", { value: property });
          fireEvent(pane, event);
        };
        transition("transitionrun");
        for (const width of [845, 847, 848, 848, 849]) {
          layoutFrame(width, width === 848 ? 1850 : 1900);
        }
        layoutFrame(850, 1200);
        transition(endEvent);
        frame();
        expect(scroller.scrollTop).toBe(700);

        transition("transitionrun");
        resize(848, 1850, order);
        frame();
        expect(scroller.scrollTop).toBe(700); // No premature jump to 1250.
        resize(600, 2200, order);
        transition(endEvent);
        frame();
        expect(scroller.scrollTop).toBe(1250);

        // Stop the next transition without another resize. Its final width/
        // height must become the reference for the next temporary clamp.
        transition("transitionrun");
        resize(700, 2050, order);
        frame();
        transition(endEvent);
        frame();
        resize(950, 1200, order);
        resize(700, 2050, order);
        expect(scroller.scrollTop).toBe(1250);
        expect(scroller).toHaveAttribute("data-following", "false");
      },
    );

    it("recognizes an already-running grid transition but ignores an unrelated opacity animation", async () => {
      const { scroller, resize } = reflowFixture();
      const pane = scroller.closest(".v2-sidebar-layout")!;
      let property = "grid-template-columns";
      Object.defineProperty(pane, "getAnimations", { value: () => [{ transitionProperty: property, playState: "running" }] });
      const settle = async () => { await act(async () => {
        await new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done())));
      }); };
      resize(848, 1850, order);
      await settle(); // No transitionrun event: it may predate the observer.
      resize(850, 1200, order);
      resize(848, 1850, order);
      expect(scroller.scrollTop).toBe(700);
      resize(600, 2200, order);
      property = "opacity";
      resize(700, 2050, order);
      await settle();
      resize(950, 1200, order);
      resize(700, 2050, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });

    it.each([".v2-sidebar-layout", ".v2-workbench-slot"])("waits for the real %s splitter release even without another resize", async selector => {
      const { scroller, resize } = reflowFixture();
      const pane = document.querySelector(selector)!;
      const settle = async () => { await act(async () => {
        await new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done())));
      }); };
      pane.setAttribute("data-resizing", "true");
      resize(848, 1850, order);
      await settle();
      resize(850, 1200, order);
      resize(848, 1850, order);
      expect(scroller.scrollTop).toBe(700);
      resize(600, 2200, order);
      expect(scroller.scrollTop).toBe(1250);
      resize(700, 2050, order);
      await settle();
      pane.removeAttribute("data-resizing");
      await settle();
      resize(950, 1200, order);
      resize(700, 2050, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });

    it("can scroll down in small steps and resume following at the end", () => {
      const { scroller, scroll, resize } = reflowFixture();
      resize(950, 1200, order);
      scroll(697);
      scroll(699);
      expect(scroller).toHaveAttribute("data-following", "false");
      expect(readPersistedThreadScrollMemory("geometry", "thread")).toMatchObject({ top: 699, following: false });
      scroll(700);
      expect(scroller).toHaveAttribute("data-following", "true");
    });

    it("can manually choose the former offset in a different layout", () => {
      const { scroller, scroll, resize } = reflowFixture();
      resize(950, 1200, order);
      resize(950, 2000);
      scroll(1250); // Now reachable, but not restored: the pane is still wider.
      resize(1100, 1000, order);
      expect(scroller.scrollTop).toBe(500);
      resize(950, 2000, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });

    it.each([
      ["width", 700, 2200],
      ["content height", 600, 2050],
      ["both", 700, 2050],
    ] as const)("restores to the last settled %s without an intervening scroll", async (_, width, height) => {
      const { scroller, resize } = reflowFixture();
      resize(width, height); // The readable top is unchanged; the UA need not send a scroll event.
      await act(async () => {
        await new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done())));
      });
      resize(950, 1200, order);
      expect(scroller.scrollTop).toBe(700);
      resize(width, height, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
      expect(readPersistedThreadScrollMemory("geometry", "thread")).toMatchObject({ top: 1250, following: false });
    });

    it("does not treat a passing animation frame as a settled reading layout", () => {
      const { scroller, resize } = reflowFixture();
      resize(700, 2050, order);
      resize(950, 1200, order);
      resize(700, 2050, order);
      expect(scroller.scrollTop).toBe(700);
      resize(600, 2200, order);
      expect(scroller.scrollTop).toBe(1250);
      expect(scroller).toHaveAttribute("data-following", "false");
    });
  });
});
