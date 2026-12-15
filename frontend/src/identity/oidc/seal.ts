import { createHash, createHmac, randomBytes, timingSafeEqual } from "node:crypto";
import { ownerIdSchema } from "@/identity/identity-schema";

export const SESSION_COOKIE = "heimdall.session";
export const PKCE_COOKIE = "heimdall.oidc.pkce";

const CHUNK = 3_000;
const MAX_CHUNKS = 8;
export const SESSION_TTL_SECONDS = 12 * 60 * 60;
const ALICE_SUBJECT = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa";

export interface SessionPayload {
  accessToken: string;
  refreshToken?: string;
  expiresAt: number;
  subject: string;
  email?: string;
  ownerId: string;
  owners: string[];
}

export interface PkcePayload {
  verifier: string;
  state: string;
}

export interface CookieReader {
  get(name: string): { value: string } | undefined;
}

export interface CookieOptions {
  httpOnly: boolean;
  secure: boolean;
  sameSite: "lax";
  path: string;
  maxAge: number;
}

export interface CookieWriter {
  set(name: string, value: string, options: CookieOptions): void;
}

/** HttpOnly, Secure, SameSite=Lax. Localhost is a secure context, so Secure still sticks on http://localhost. */
export function cookieOpts(maxAge: number): CookieOptions {
  return {
    httpOnly: true,
    secure: true,
    sameSite: "lax",
    path: "/",
    maxAge,
  };
}

export function safeEqual(a: string, b: string): boolean {
  const left = Buffer.from(a);
  const right = Buffer.from(b);
  if (left.length !== right.length) return false;
  return timingSafeEqual(left, right);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function sign(purpose: string, body: string, secret: string): string {
  return createHmac("sha256", secret).update(purpose).update(".").update(body).digest("base64url");
}

function seal(purpose: string, payload: unknown, secret: string): string {
  const body = Buffer.from(JSON.stringify(payload), "utf8").toString("base64url");
  return `v1.${body}.${sign(purpose, body, secret)}`;
}

function unseal(purpose: string, raw: string, secret: string): unknown | null {
  const parts = raw.split(".");
  if (parts.length !== 3 || parts[0] !== "v1") return null;
  const body = parts[1];
  const sig = parts[2];
  if (!body || !sig) return null;
  if (!safeEqual(sig, sign(purpose, body, secret))) return null;
  try {
    return JSON.parse(Buffer.from(body, "base64url").toString("utf8")) as unknown;
  } catch {
    return null;
  }
}

export function sealSession(payload: SessionPayload, secret: string): string {
  return seal("session", payload, secret);
}

export function openSession(raw: string, secret: string): SessionPayload | null {
  const parsed = unseal("session", raw, secret);
  if (!isRecord(parsed)) return null;
  const { accessToken, subject, expiresAt, refreshToken, email } = parsed;
  if (typeof accessToken !== "string" || accessToken.length < 10 || accessToken.length > 20_000) return null;
  if (typeof subject !== "string" || subject.length < 1 || subject.length > 256) return null;
  if (typeof expiresAt !== "number" || !Number.isFinite(expiresAt)) return null;
  const owner = ownerIdSchema.safeParse(parsed.ownerId);
  if (!owner.success) return null;
  if (
    refreshToken !== undefined &&
    (typeof refreshToken !== "string" || refreshToken.length < 1 || refreshToken.length > 20_000)
  ) {
    return null;
  }
  if (email !== undefined && (typeof email !== "string" || email.length > 320)) return null;
  const owners = parseOwnerList(Array.isArray(parsed.owners) ? parsed.owners.map((item) => String(item)) : []);
  const list = owners.length > 0 ? owners : [owner.data];
  if (!list.includes(owner.data)) list.unshift(owner.data);
  return {
    accessToken,
    ...(typeof refreshToken === "string" ? { refreshToken } : {}),
    expiresAt,
    subject,
    ...(typeof email === "string" && email.length > 0 ? { email } : {}),
    ownerId: owner.data,
    owners: list,
  };
}

export function sealPkce(payload: PkcePayload, secret: string): string {
  return seal("pkce", payload, secret);
}

export function openPkce(raw: string, secret: string): PkcePayload | null {
  const parsed = unseal("pkce", raw, secret);
  if (!isRecord(parsed)) return null;
  const { verifier, state } = parsed;
  if (typeof verifier !== "string" || verifier.length < 43 || verifier.length > 128) return null;
  if (typeof state !== "string" || state.length < 16 || state.length > 128) return null;
  return { verifier, state };
}

export function codeChallengeS256(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}

export function newPkce(): { verifier: string; challenge: string; state: string } {
  const verifier = randomBytes(32).toString("base64url");
  const state = randomBytes(16).toString("base64url");
  return { verifier, challenge: codeChallengeS256(verifier), state };
}

/** A refresh token keeps the sealed session usable after the access token expires. */
export function sessionIsActive(session: SessionPayload, now = Date.now()): boolean {
  if (session.refreshToken) return true;
  return session.expiresAt > now;
}

export function sessionCookieMaxAge(session: SessionPayload, now = Date.now()): number {
  if (session.refreshToken) return SESSION_TTL_SECONDS;
  return Math.max(30, Math.floor((session.expiresAt - now) / 1000));
}

export function accessTokenExpiring(session: SessionPayload, now = Date.now(), skewMs = 60_000): boolean {
  return session.expiresAt - now <= skewMs;
}

export function writeNamed(jar: CookieWriter, name: string, value: string, maxAge: number): void {
  const opts = cookieOpts(maxAge);
  const clear = { ...opts, maxAge: 0 };
  for (let i = 0; i < MAX_CHUNKS; i += 1) jar.set(`${name}.${i}`, ".", clear);
  if (value.length <= CHUNK) {
    jar.set(name, value, opts);
    return;
  }
  const parts: string[] = [];
  for (let i = 0; i < value.length; i += CHUNK) parts.push(value.slice(i, i + CHUNK));
  if (parts.length > MAX_CHUNKS) throw new Error("session cookie exceeds browser limits");
  jar.set(name, `c.${parts.length}`, opts);
  parts.forEach((part, index) => jar.set(`${name}.${index}`, part, opts));
}

export function readNamed(jar: CookieReader, name: string): string | null {
  const root = jar.get(name)?.value;
  if (!root || root === ".") return null;
  if (root.startsWith("c.")) {
    const count = Number(root.slice(2));
    if (!Number.isInteger(count) || count < 1 || count > MAX_CHUNKS) return null;
    let out = "";
    for (let i = 0; i < count; i += 1) {
      const part = jar.get(`${name}.${i}`)?.value;
      if (!part || part === ".") return null;
      out += part;
      if (out.length > CHUNK * MAX_CHUNKS) return null;
    }
    return out;
  }
  return root;
}

export function clearNamed(jar: CookieWriter, name: string): void {
  const clear = { ...cookieOpts(0), maxAge: 0 };
  jar.set(name, ".", clear);
  for (let i = 0; i < MAX_CHUNKS; i += 1) jar.set(`${name}.${i}`, ".", clear);
}

export function clearSessionCookie(jar: CookieWriter): void {
  clearNamed(jar, SESSION_COOKIE);
}

export function clearPkceCookie(jar: CookieWriter): void {
  clearNamed(jar, PKCE_COOKIE);
}

export function decodeJwtPayload(token: string): Record<string, unknown> | null {
  const parts = token.split(".");
  if (parts.length < 2) return null;
  const payload = parts[1];
  if (!payload || payload.length > 16_384) return null;
  try {
    const parsed: unknown = JSON.parse(Buffer.from(payload, "base64url").toString("utf8"));
    return isRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

export function claimString(claims: Record<string, unknown> | null, key: string, max: number): string | undefined {
  const value = claims?.[key];
  if (typeof value !== "string" || value.length < 1 || value.length > max) return undefined;
  return value;
}

export function parseOwnerList(parts: string[]): string[] {
  const out: string[] = [];
  for (const part of parts) {
    const parsed = ownerIdSchema.safeParse(part);
    if (parsed.success && !out.includes(parsed.data)) out.push(parsed.data);
  }
  return out;
}

/**
 * Owners offered in the console. Must mirror API memberships (demo-api.env);
 * the API still enforces grants. HEIMDALL_DEMO_OWNERS overrides Alice only.
 * HEIMDALL_UI_OWNER_MAP is `sub:owner-a|owner-b` for other subjects.
 */
export function ownersForSubject(
  subject: string,
  env: { demoOwners?: string; ownerMap?: string } = {},
): string[] {
  const demoRaw = env.demoOwners ?? process.env.HEIMDALL_DEMO_OWNERS ?? "";
  const mapRaw = env.ownerMap ?? process.env.HEIMDALL_UI_OWNER_MAP ?? "";
  if (subject === ALICE_SUBJECT) {
    const demo = parseOwnerList(demoRaw.split(","));
    // Default owner-a only — matches HEIMDALL_MEMBERSHIPS for alice.
    return demo.length > 0 ? demo : ["owner-a"];
  }
  if (mapRaw) {
    for (const entry of mapRaw.split(",")) {
      const splitAt = entry.indexOf(":");
      if (splitAt <= 0) continue;
      const sub = entry.slice(0, splitAt).trim();
      const owners = entry.slice(splitAt + 1);
      if (sub === subject) {
        const list = parseOwnerList(owners.split("|"));
        if (list.length > 0) return list;
      }
    }
  }
  switch (subject) {
    case "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb":
      return ["owner-b"];
    case "cccccccc-cccc-cccc-cccc-cccccccccccc":
    case "dddddddd-dddd-dddd-dddd-dddddddddddd":
      return ["owner-a"];
    default:
      return ["owner-a"];
  }
}

export function publicSession(session: SessionPayload | null): {
  authenticated: boolean;
  subject: string | null;
  ownerId: string | null;
  email: string | null;
} {
  if (!session) {
    return { authenticated: false, subject: null, ownerId: null, email: null };
  }
  return {
    authenticated: true,
    subject: session.subject,
    ownerId: session.ownerId,
    email: session.email ?? null,
  };
}
