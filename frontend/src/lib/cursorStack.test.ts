import { describe, expect, it } from "vitest";
import { isRepeatedCursor, pushCursor, resetCursorStack } from "./cursorStack";

describe("cursorStack", () => {
  it("resets to a single empty cursor", () => {
    expect(resetCursorStack()).toEqual([""]);
  });

  it("appends a new cursor and refuses repeats or empty", () => {
    const stack = [""];
    expect(pushCursor(stack, "a")).toEqual(["", "a"]);
    expect(pushCursor(["", "a"], "a")).toEqual(["", "a"]);
    expect(pushCursor(["", "a"], "")).toEqual(["", "a"]);
    expect(isRepeatedCursor(["", "a"], "a")).toBe(true);
    expect(isRepeatedCursor(["", "a"], "b")).toBe(false);
  });
});
