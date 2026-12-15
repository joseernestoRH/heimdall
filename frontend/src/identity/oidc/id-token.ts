import { createPublicKey, createVerify } from "node:crypto";
import { safeEqual } from "./seal";
import { isRecord, readJsonLimited } from "./limited-json";

const CLOCK_SKEW_SEC = 60;
const JWKS_TTL_MS = 5 * 60_000;

export type IdTokenFailure = "malformed" | "signature" | "iss" | "aud" | "exp" | "nbf" | "nonce_mismatch" | "sub";

export interface IdTokenExpectations {
  issuers: string[];
  audience: string;
  /** When set, the ID token nonce must match the value stored at login. */
  nonce?: string;
  /** When set, `sub` must match the existing session subject (refresh). */
  subject?: string;
  nowSec?: number;
}

interface RsaJwk {
  kty: string;
  n: string;
  e: string;
  kid?: string;
  alg?: string;
  use?: string;
}

const jwksCache = new Map<string, { at: number; keys: RsaJwk[] }>();

export function clearJwksCache(): void {
  jwksCache.clear();
}

function decodeJson(segment: string): Record<string, unknown> | null {
  if (!segment || segment.length > 16_384) return null;
  try {
    const parsed: unknown = JSON.parse(Buffer.from(segment, "base64url").toString("utf8"));
    return isRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

function asRsaJwk(value: unknown): RsaJwk | null {
  if (!isRecord(value)) return null;
  if (value.kty !== "RSA") return null;
  if (typeof value.n !== "string" || typeof value.e !== "string") return null;
  if (value.n.length < 16 || value.n.length > 8192) return null;
  if (value.e.length < 1 || value.e.length > 32) return null;
  if (value.use !== undefined && value.use !== "sig") return null;
  if (value.alg !== undefined && value.alg !== "RS256") return null;
  const kid = typeof value.kid === "string" && value.kid.length > 0 && value.kid.length <= 256 ? value.kid : undefined;
  return { kty: "RSA", n: value.n, e: value.e, ...(kid ? { kid } : {}) };
}

function parseJwks(json: unknown): RsaJwk[] {
  if (!isRecord(json) || !Array.isArray(json.keys)) return [];
  const keys: RsaJwk[] = [];
  for (const item of json.keys) {
    const key = asRsaJwk(item);
    if (key) keys.push(key);
  }
  return keys;
}

export async function loadJwks(jwksUri: string, force = false): Promise<RsaJwk[]> {
  const hit = jwksCache.get(jwksUri);
  if (!force && hit && Date.now() - hit.at < JWKS_TTL_MS) return hit.keys;
  try {
    const res = await fetch(jwksUri, {
      headers: { accept: "application/json" },
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(4_000),
    });
    if (!res.ok) return hit?.keys ?? [];
    const keys = parseJwks(await readJsonLimited(res));
    if (keys.length === 0) return hit?.keys ?? [];
    jwksCache.set(jwksUri, { at: Date.now(), keys });
    return keys;
  } catch {
    return hit?.keys ?? [];
  }
}

/**
 * Verifies an RS256 ID token with a JWKS public key.
 * The algorithm is fixed to RSA-SHA256; `alg` in the header cannot select HMAC or `none`.
 * Access tokens are not verified here — the Go API checks those.
 */
export function verifyRs256Jwt(token: string, keys: RsaJwk[]): Record<string, unknown> | null {
  if (token.length < 20 || token.length > 20_000) return null;
  const parts = token.split(".");
  if (parts.length !== 3) return null;
  const [h, p, s] = parts;
  if (!h || !p || !s) return null;
  const header = decodeJson(h);
  if (!header || header.alg !== "RS256" || header.crit !== undefined) return null;
  const kid = typeof header.kid === "string" ? header.kid : undefined;
  const input = `${h}.${p}`;
  for (const key of keys) {
    if (kid && key.kid !== kid) continue;
    try {
      const pub = createPublicKey({ key: { kty: "RSA", n: key.n, e: key.e }, format: "jwk" });
      const verifier = createVerify("RSA-SHA256");
      verifier.update(input);
      verifier.end();
      if (!verifier.verify(pub, Buffer.from(s, "base64url"))) continue;
      return decodeJson(p);
    } catch {
      continue;
    }
  }
  return null;
}

export function validateIdTokenClaims(claims: Record<string, unknown>, expected: IdTokenExpectations): IdTokenFailure | null {
  if (typeof claims.sub !== "string" || claims.sub.length < 1 || claims.sub.length > 256) return "malformed";
  const iss = typeof claims.iss === "string" ? claims.iss.replace(/\/$/, "") : "";
  const allowed = expected.issuers.map((item) => item.replace(/\/$/, "")).filter((item) => item.length > 0);
  if (!iss || !allowed.includes(iss)) return "iss";

  const audiences = audienceValues(claims.aud);
  if (!audiences || !audiences.includes(expected.audience)) return "aud";
  if (audiences.length > 1 && claims.azp !== expected.audience) return "aud";

  const now = expected.nowSec ?? Math.floor(Date.now() / 1000);
  if (typeof claims.exp !== "number" || !Number.isFinite(claims.exp) || claims.exp <= now - CLOCK_SKEW_SEC) return "exp";
  if (claims.nbf !== undefined && (typeof claims.nbf !== "number" || !Number.isFinite(claims.nbf) || claims.nbf > now + CLOCK_SKEW_SEC)) {
    return "nbf";
  }

  if (expected.nonce !== undefined) {
    if (typeof claims.nonce !== "string" || !safeEqual(claims.nonce, expected.nonce)) return "nonce_mismatch";
  }
  if (expected.subject !== undefined && claims.sub !== expected.subject) return "sub";
  return null;
}

function audienceValues(aud: unknown): string[] | null {
  if (typeof aud === "string" && aud.length > 0) return [aud];
  if (!Array.isArray(aud) || aud.length === 0) return null;
  const values: string[] = [];
  for (const item of aud) {
    if (typeof item !== "string" || item.length === 0) return null;
    values.push(item);
  }
  return values;
}

export async function verifyIdToken(
  token: string,
  jwksUri: string,
  expected: IdTokenExpectations,
): Promise<{ ok: true; claims: Record<string, unknown> } | { ok: false; reason: IdTokenFailure }> {
  let claims = verifyRs256Jwt(token, await loadJwks(jwksUri));
  if (!claims) claims = verifyRs256Jwt(token, await loadJwks(jwksUri, true));
  if (!claims) return { ok: false, reason: "signature" };
  const reason = validateIdTokenClaims(claims, expected);
  if (reason) return { ok: false, reason };
  return { ok: true, claims };
}
