import { describe, expect, it } from "vitest";
import { formatDuration, formatMs, formatRatio, formatUtc, formatUtcAxis } from "./format";

describe("format", () => {
  it("never renders missing values as zero or 100%", () => {
    expect(formatRatio(null)).toBe("—");
    expect(formatMs(null)).toBe("—");
    expect(formatDuration(null)).toBe("—");
  });

  it("truncates uptime so near-perfect is not shown as 100%", () => {
    expect(formatRatio(0.99996)).toBe("99.99%");
    expect(formatRatio(1)).toBe("100%");
    expect(formatRatio(0.29)).toBe("29.00%");
    expect(formatRatio(0)).toBe("0.00%");
  });

  it("formats milliseconds with units", () => {
    expect(formatMs(4.25)).toBe("4.3 ms");
    expect(formatMs(1234)).toBe("1,234 ms");
    expect(formatMs(12_500)).toBe("12.5 s");
  });

  it("formats timestamps in UTC", () => {
    expect(formatUtc("2026-12-15T14:38:10Z")).toBe("2026-12-15 14:38:10 UTC");
    expect(formatUtcAxis(Date.parse("2026-12-15T14:38:10Z"), 3600_000)).toBe("14:38");
    expect(formatUtcAxis(Date.parse("2026-12-15T14:38:10Z"), 7 * 86400_000)).toBe("Dec 15 14:38");
  });

  it("formats durations", () => {
    expect(formatDuration(42)).toBe("42s");
    expect(formatDuration(420)).toBe("7m");
    expect(formatDuration(3 * 3600 + 120)).toBe("3h 2m");
    expect(formatDuration(3 * 86400 + 7200)).toBe("3d 2h");
  });
});
