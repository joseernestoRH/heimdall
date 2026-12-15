import { describe, expect, it } from "vitest";
import { overviewFixture, rowFixture } from "@/test/fixtures";
import { needsAttention, scopeLabel } from "./scope";

describe("scopeLabel", () => {
  it("claims whole fleet only when wholeFleet is true", () => {
    const whole = overviewFixture([rowFixture()]);
    expect(scopeLabel(whole)).toContain("all monitors for this owner");

    const midLast = overviewFixture([rowFixture()], {
      scope: {
        monitors: 1,
        complete: true,
        hasMore: false,
        wholeFleet: false,
        nextCursor: "",
        pageLimit: 100,
        perMonitorSampleLimit: 2000,
        recentLimit: 30,
        deadlineMs: 5000,
      },
    });
    expect(scopeLabel(midLast)).toContain("not the whole fleet");
    expect(scopeLabel(midLast)).not.toContain("all monitors");

    const more = overviewFixture([rowFixture()], {
      scope: {
        monitors: 1,
        complete: false,
        hasMore: true,
        wholeFleet: false,
        nextCursor: "c1",
        pageLimit: 100,
        perMonitorSampleLimit: 2000,
        recentLimit: 30,
        deadlineMs: 5000,
      },
    });
    expect(scopeLabel(more)).toContain("more exist");
  });

  it("treats unknown incident lookups as needing attention", () => {
    expect(needsAttention(rowFixture({ openIncidentKnown: false }))).toBe(true);
    expect(needsAttention(rowFixture({ openIncidentKnown: true, openIncident: null }))).toBe(false);
  });
});
