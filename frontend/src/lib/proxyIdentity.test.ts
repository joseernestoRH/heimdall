import { describe, expect, it } from "vitest";
import { requireExpectedOwner } from "./proxyIdentity";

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
