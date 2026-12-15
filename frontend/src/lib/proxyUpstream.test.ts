import { describe, expect, it } from "vitest";
import { validateDevUpstream } from "./proxyUpstream";

describe("validateDevUpstream", () => {
  it("allows loopback http(s)", () => {
    expect(validateDevUpstream("http://127.0.0.1:8080").hostname).toBe("127.0.0.1");
    expect(validateDevUpstream("http://localhost:8080").hostname).toBe("localhost");
  });

  it("rejects non-loopback and bad schemes when auth mode is not oidc", () => {
    const prev = process.env.HEIMDALL_AUTH_MODE;
    delete process.env.HEIMDALL_AUTH_MODE;
    expect(() => validateDevUpstream("http://example.com")).toThrow(/loopback/);
    expect(() => validateDevUpstream("ftp://127.0.0.1")).toThrow(/scheme/);
    expect(() => validateDevUpstream("not a url")).toThrow();
    process.env.HEIMDALL_AUTH_MODE = prev;
  });

  it("allows operator-configured non-loopback upstream when OIDC mode is set", () => {
    const prev = process.env.HEIMDALL_AUTH_MODE;
    process.env.HEIMDALL_AUTH_MODE = "oidc";
    expect(validateDevUpstream("http://heimdall-api:8080").hostname).toBe("heimdall-api");
    expect(validateDevUpstream("http://api.heimdall.local:8080").hostname).toBe("api.heimdall.local");
    process.env.HEIMDALL_AUTH_MODE = prev;
  });
});
