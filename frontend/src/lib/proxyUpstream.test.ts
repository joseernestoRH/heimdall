import { describe, expect, it } from "vitest";
import { validateDevUpstream, validateOidcUpstream } from "./proxyUpstream";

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
    if (prev === undefined) delete process.env.HEIMDALL_AUTH_MODE;
    else process.env.HEIMDALL_AUTH_MODE = prev;
  });

  it("allows operator-configured non-loopback upstream when OIDC mode is set", () => {
    const prev = process.env.HEIMDALL_AUTH_MODE;
    process.env.HEIMDALL_AUTH_MODE = "oidc";
    expect(validateDevUpstream("http://heimdall-api:8080").hostname).toBe("heimdall-api");
    expect(validateDevUpstream("http://api.heimdall.local:8080").hostname).toBe("api.heimdall.local");
    if (prev === undefined) delete process.env.HEIMDALL_AUTH_MODE;
    else process.env.HEIMDALL_AUTH_MODE = prev;
  });
});

describe("validateOidcUpstream", () => {
  it("allows the demo API hostname and loopback", () => {
    expect(validateOidcUpstream("http://heimdall-api:8080").hostname).toBe("heimdall-api");
    expect(validateOidcUpstream("http://127.0.0.1:8080").hostname).toBe("127.0.0.1");
  });

  it("rejects metadata hosts, credentials, and bad schemes", () => {
    expect(() => validateOidcUpstream("http://169.254.169.254/")).toThrow(/not allowed/);
    expect(() => validateOidcUpstream("http://user:pass@heimdall-api:8080")).toThrow(/credentials/);
    expect(() => validateOidcUpstream("ftp://heimdall-api")).toThrow(/scheme/);
  });
});
