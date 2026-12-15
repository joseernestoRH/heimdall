import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import {
  codeChallengeS256,
  newPkce,
  openPkce,
  openSession,
  ownersForSubject,
  publicSession,
  readNamed,
  sealPkce,
  sealSession,
  writeNamed,
  type CookieWriter,
  type SessionPayload,
} from "./seal";

const SECRET = "demo-lab-session-secret-not-for-production";

function session(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    accessToken: "header.payload.signature-token",
    refreshToken: "refresh-token-value",
    expiresAt: Date.now() + 60_000,
    subject: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
    email: "alice@heimdall.local",
    ownerId: "owner-a",
    owners: ["owner-a", "owner-b"],
    ...overrides,
  };
}

class MemJar implements CookieWriter {
  readonly values = new Map<string, string>();
  get(name: string): { value: string } | undefined {
    const value = this.values.get(name);
    return value === undefined ? undefined : { value };
  }
  set(name: string, value: string, options: { maxAge: number }): void {
    if (options.maxAge === 0) this.values.delete(name);
    else this.values.set(name, value);
  }
}

describe("oidc session seal", () => {
  it("round-trips a session and does not embed the raw access token", () => {
    const payload = session({ accessToken: "super-secret-token-value" });
    const sealed = sealSession(payload, SECRET);
    expect(sealed.startsWith("v1.")).toBe(true);
    expect(sealed).not.toContain("super-secret-token-value");
    expect(openSession(sealed, SECRET)?.accessToken).toBe("super-secret-token-value");
    expect(openSession(sealed, "other-secret-value-xxxx")).toBeNull();
  });

  it("rejects a tampered seal and a pkce cookie opened as a session", () => {
    const sealed = sealSession(session(), SECRET);
    const flipped = `${sealed.slice(0, -1)}${sealed.endsWith("a") ? "b" : "a"}`;
    expect(openSession(flipped, SECRET)).toBeNull();
    const pkce = sealPkce({ verifier: "a".repeat(43), state: "b".repeat(22) }, SECRET);
    expect(openSession(pkce, SECRET)).toBeNull();
    expect(openPkce(pkce, SECRET)?.state).toBe("b".repeat(22));
  });

  it("chunks cookies that exceed a single browser cookie", () => {
    const payload = session({ accessToken: `tok.${"x".repeat(5000)}.sig` });
    const jar = new MemJar();
    const sealed = sealSession(payload, SECRET);
    writeNamed(jar, "heimdall.session", sealed, 60);
    expect(jar.get("heimdall.session")?.value.startsWith("c.")).toBe(true);
    expect(readNamed(jar, "heimdall.session")).toBe(sealed);
    expect(openSession(readNamed(jar, "heimdall.session") ?? "", SECRET)?.ownerId).toBe("owner-a");
  });

  it("uses the RFC 7636 S256 vector", () => {
    const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk";
    expect(codeChallengeS256(verifier)).toBe("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM");
    const pair = newPkce();
    expect(pair.challenge).toBe(createHash("sha256").update(pair.verifier).digest("base64url"));
  });

  it("offers alice owner-a by default; HEIMDALL_DEMO_OWNERS can override", () => {
    expect(ownersForSubject("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", { demoOwners: "" })).toEqual(["owner-a"]);
    expect(ownersForSubject("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", { demoOwners: "owner-a,owner-b" })).toEqual([
      "owner-a",
      "owner-b",
    ]);
    expect(ownersForSubject("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", { ownerMap: "", demoOwners: "" })).toEqual(["owner-b"]);
  });

  it("does not put tokens in the public session view", () => {
    const payload = session();
    const view = publicSession(payload);
    expect(Object.keys(view).sort()).toEqual(["authenticated", "email", "ownerId", "subject"]);
    expect(JSON.stringify(view)).not.toContain(payload.accessToken);
    expect(publicSession(null)).toEqual({ authenticated: false, subject: null, ownerId: null, email: null });
  });
});
