import { describe, expect, it } from "vitest";
import { validateDevUpstream } from "./proxyUpstream";

describe("validateDevUpstream", () => {
  it("allows loopback http(s)", () => {
    expect(validateDevUpstream("http://127.0.0.1:8080").hostname).toBe("127.0.0.1");
    expect(validateDevUpstream("http://localhost:8080").hostname).toBe("localhost");
  });

  it("rejects non-loopback and bad schemes", () => {
    expect(() => validateDevUpstream("http://example.com")).toThrow(/loopback/);
    expect(() => validateDevUpstream("ftp://127.0.0.1")).toThrow(/scheme/);
    expect(() => validateDevUpstream("not a url")).toThrow();
  });
});
