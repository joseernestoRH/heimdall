import { createHash, createHmac } from "node:crypto";
import { describe, expect, it } from "vitest";
import {
  codeChallengeS256,
  isLegacyPlaintextSeal,
  newPkce,
  openPkce,
  openSession,
  ownersForSubject,
  publicSession,
  readNamed,
  sealPkce,
  sealSession,
  SESSION_TTL_SECONDS,
  sessionIsActive,
  writeNamed,
  type CookieWriter,
  type SessionPayload,
} from "./seal";

const SECRET = "demo-lab-session-secret-not-for-production";

function session(overrides: Partial<SessionPayload> = {}): SessionPayload {
  const now = Date.now();
  return {
    accessToken: "header.payload.signature-token",
    refreshToken: "refresh-token-value",
    expiresAt: now + 60_000,
    issuedAt: now,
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
    expect(sealed.startsWith("v2.")).toBe(true);
    expect(sealed).not.toContain("super-secret-token-value");
    const ciphertext = Buffer.from(sealed.split(".")[2] ?? "", "base64url").toString("utf8");
    expect(ciphertext).not.toContain("super-secret-token-value");
    expect(ciphertext.startsWith("{")).toBe(false);
    expect(openSession(sealed, SECRET)?.accessToken).toBe("super-secret-token-value");
    expect(openSession(sealed, "other-secret-value-xxxx")).toBeNull();
  });

  it("rejects a tampered seal and a pkce cookie opened as a session", () => {
    const sealed = sealSession(session(), SECRET);
    const parts = sealed.split(".");
    // Flip a byte in the ciphertext segment so AES-GCM auth must fail.
    const ct = parts[2] ?? "";
    const flippedCt = `${ct.slice(0, 4)}${ct[4] === "A" ? "B" : "A"}${ct.slice(5)}`;
    const flipped = [parts[0], parts[1], flippedCt, parts[3]].join(".");
    expect(openSession(flipped, SECRET)).toBeNull();
    const pkce = sealPkce({ verifier: "a".repeat(43), state: "b".repeat(22), nonce: "c".repeat(22) }, SECRET);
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

  it("returns no owners unless HEIMDALL_UI_OWNER_MAP lists the subject", () => {
    expect(ownersForSubject("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", { ownerMap: "" })).toEqual([]);
    expect(
      ownersForSubject("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", {
        ownerMap: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa:owner-a|owner-b",
      }),
    ).toEqual(["owner-a", "owner-b"]);
    expect(ownersForSubject("unknown-subject", { ownerMap: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa:owner-a" })).toEqual([]);
  });

  it("reads a v1 HMAC seal once, then a rewrite is encrypted", () => {
    const expiresAt = Date.now() + 60_000;
    const legacy = {
      accessToken: "super-secret-token-value",
      refreshToken: "refresh-token-value",
      expiresAt,
      subject: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
      email: "alice@heimdall.local",
      ownerId: "owner-a",
      owners: ["owner-a"],
    };
    const body = Buffer.from(JSON.stringify(legacy), "utf8").toString("base64url");
    const sig = createHmac("sha256", SECRET).update("session").update(".").update(body).digest("base64url");
    const v1 = `v1.${body}.${sig}`;
    expect(isLegacyPlaintextSeal(v1)).toBe(true);
    expect(Buffer.from(body, "base64url").toString("utf8")).toContain("super-secret-token-value");
    const opened = openSession(v1, SECRET);
    expect(opened?.accessToken).toBe("super-secret-token-value");
    expect(opened?.issuedAt).toBe(expiresAt - SESSION_TTL_SECONDS * 1000);
    const rewritten = sealSession(opened!, SECRET);
    expect(rewritten.startsWith("v2.")).toBe(true);
    expect(Buffer.from(rewritten.split(".")[2] ?? "", "base64url").toString("utf8")).not.toContain("super-secret-token-value");
  });

  it("ends the session 12h after issuedAt even when a refresh token is present", () => {
    const issuedAt = Date.now() - SESSION_TTL_SECONDS * 1000 - 1_000;
    expect(sessionIsActive(session({ issuedAt }))).toBe(false);
    expect(openSession(sealSession(session({ issuedAt }), SECRET), SECRET)).toBeNull();
  });

  it("does not put tokens in the public session view", () => {
    const payload = session();
    const view = publicSession(payload);
    expect(Object.keys(view).sort()).toEqual(["authenticated", "email", "ownerId", "subject"]);
    expect(JSON.stringify(view)).not.toContain(payload.accessToken);
    expect(publicSession(null)).toEqual({ authenticated: false, subject: null, ownerId: null, email: null });
  });
});
