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

  it("allows compose API host only when OIDC mode is set", () => {
    const prev = process.env.HEIMDALL_AUTH_MODE;
    process.env.HEIMDALL_AUTH_MODE = "oidc";
    expect(validateDevUpstream("http://heimdall-api:8080").hostname).toBe("heimdall-api");
    process.env.HEIMDALL_AUTH_MODE = prev;
    expect(() => validateDevUpstream("http://heimdall-api:8080")).toThrow(/loopback/);
  });
});
