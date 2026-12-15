import { describe, expect, it } from "vitest";
import { requireExpectedOwner, upstreamProxyHeaders } from "./proxyIdentity";

describe("requireExpectedOwner", () => {
  it("accepts a matching valid identity", () => {
    expect(requireExpectedOwner("dev-owner", "dev-owner")).toEqual({ ok: true, expected: "dev-owner" });
  });

  it("rejects missing and empty headers", () => {
    expect(requireExpectedOwner(null, "dev-owner")).toMatchObject({ ok: false, code: "identity_required" });
    expect(requireExpectedOwner("", "dev-owner")).toMatchObject({ ok: false, code: "identity_required" });
    expect(requireExpectedOwner("   ", "dev-owner")).toMatchObject({ ok: false, code: "identity_required" });
  });

  it("rejects malformed identities", () => {
    expect(requireExpectedOwner("bad owner", "dev-owner")).toMatchObject({ ok: false, code: "identity_invalid" });
  });

  it("rejects mismatched identities", () => {
    expect(requireExpectedOwner("dev-owner-b", "dev-owner")).toMatchObject({ ok: false, code: "identity_mismatch" });
  });
});

describe("upstreamProxyHeaders", () => {
  it("injects the server owner and bearer and drops client credentials", () => {
    const headers = upstreamProxyHeaders(
      new Headers({
        authorization: "Bearer client-supplied",
        "x-heimdall-owner-id": "evil",
        accept: "application/json",
      }),
      "owner-a",
      "server-token",
    );
    expect(headers.get("authorization")).toBe("Bearer server-token");
    expect(headers.get("x-heimdall-owner-id")).toBe("owner-a");
    expect(headers.get("accept")).toBe("application/json");
  });

  it("does not invent an Authorization header for the development stub", () => {
    const headers = upstreamProxyHeaders(new Headers({ authorization: "Bearer client-supplied" }), "dev-owner");
    expect(headers.get("authorization")).toBeNull();
    expect(headers.get("x-heimdall-owner-id")).toBe("dev-owner");
  });
});
