import { describe, expect, it } from "vitest";
import { mergeEdits, type MonitorFormValues } from "./monitorForm";

const base: MonitorFormValues = { name: "API", url: "https://a.test.invalid", intervalSeconds: 60, timeoutSeconds: 10 };

describe("mergeEdits", () => {
  it("keeps concurrent server changes to fields this user did not edit", () => {
    const mine = { ...base, name: "API (mine)" };
    const server = { ...base, timeoutSeconds: 20 };
    expect(mergeEdits(base, mine, server)).toEqual({ ...base, name: "API (mine)", timeoutSeconds: 20 });
  });

  it("prefers this user's value when both sides edited the same field", () => {
    const mine = { ...base, intervalSeconds: 120 };
    const server = { ...base, intervalSeconds: 300 };
    expect(mergeEdits(base, mine, server).intervalSeconds).toBe(120);
  });
});
