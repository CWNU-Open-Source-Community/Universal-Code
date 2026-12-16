import { describe, expect, it } from "vitest";
import { threadDisplayTitle } from "./thread-title";

describe("thread display title", () => {
  const goal = "请帮我创建一个演示文稿，主题是河口湿地的候鸟迁徙，分为三节，附上路线示意图和近期观测记录";
  it("keeps the subject of a long request in both the first and a later known revision", () => {
    expect(threadDisplayTitle({ title: goal, version: 1 })).toBe("河口湿地的候鸟迁徙");
    expect(threadDisplayTitle({ title: goal, version: 9 }, goal)).toBe("河口湿地的候鸟迁徙");
    const english = "Please create a weekly review of engineering quality and testing";
    expect(threadDisplayTitle({ title: english, version: 1 })).toBe("weekly review of engineering quality and testing");
  });

  it("keeps user titles, ambiguous revisions and short requests intact", () => {
    expect(threadDisplayTitle({ title: goal, version: 3 }, "other goal")).toBe(goal);
    expect(threadDisplayTitle({ title: goal, version: 3 })).toBe(goal);
    expect(threadDisplayTitle({ title: "创建一个新页面", version: 1 })).toBe("创建一个新页面");
  });
});
