import { createCipheriv, createDecipheriv, createHash, createHmac, randomBytes, timingSafeEqual } from "node:crypto";
import { ownerIdSchema } from "@/identity/identity-schema";

export const SESSION_COOKIE = "heimdall.session";
export const PKCE_COOKIE = "heimdall.oidc.pkce";

const CHUNK = 3_000;
const MAX_CHUNKS = 8;
export const SESSION_TTL_SECONDS = 12 * 60 * 60;
export interface SessionPayload {
  accessToken: string;
  refreshToken?: string;
  expiresAt: number;
  /** Absolute session start. Refresh cannot extend past issuedAt + SESSION_TTL_SECONDS. */
  issuedAt: number;
  subject: string;
  email?: string;
  ownerId: string;
  owners: string[];
}

export interface PkcePayload {
  verifier: string;
  state: string;
  nonce: string;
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

const GCM_IV_BYTES = 12;
const GCM_TAG_BYTES = 16;

function aesKey(secret: string): Buffer {
  return createHash("sha256").update(secret, "utf8").digest();
}

/** v2 cookies are AES-256-GCM. The body is ciphertext, not base64 JSON. */
function seal(purpose: string, payload: unknown, secret: string): string {
  const iv = randomBytes(GCM_IV_BYTES);
  const cipher = createCipheriv("aes-256-gcm", aesKey(secret), iv);
  cipher.setAAD(Buffer.from(purpose, "utf8"));
  const ciphertext = Buffer.concat([cipher.update(JSON.stringify(payload), "utf8"), cipher.final()]);
  const tag = cipher.getAuthTag();
  return `v2.${iv.toString("base64url")}.${ciphertext.toString("base64url")}.${tag.toString("base64url")}`;
}

interface OpenedSeal {
  legacy: boolean;
  value: unknown;
}

/** v1 is HMAC over readable base64url JSON. Accepted once so a writer can reseal as v2. */
function unsealV1(purpose: string, raw: string, secret: string): unknown | null {
  const parts = raw.split(".");
  if (parts.length !== 3 || parts[0] !== "v1") return null;
  const body = parts[1];
  const sig = parts[2];
  if (!body || !sig) return null;
  const expected = createHmac("sha256", secret).update(purpose).update(".").update(body).digest("base64url");
  if (!safeEqual(sig, expected)) return null;
  try {
    return JSON.parse(Buffer.from(body, "base64url").toString("utf8")) as unknown;
  } catch {
    return null;
  }
}

function unsealV2(purpose: string, raw: string, secret: string): unknown | null {
  const parts = raw.split(".");
  if (parts.length !== 4 || parts[0] !== "v2") return null;
  const ivB64 = parts[1];
  const ctB64 = parts[2];
  const tagB64 = parts[3];
  if (!ivB64 || !ctB64 || !tagB64) return null;
  try {
    const iv = Buffer.from(ivB64, "base64url");
    const ciphertext = Buffer.from(ctB64, "base64url");
    const tag = Buffer.from(tagB64, "base64url");
    if (iv.length !== GCM_IV_BYTES || tag.length !== GCM_TAG_BYTES) return null;
    if (ciphertext.length < 1 || ciphertext.length > 48_000) return null;
    const decipher = createDecipheriv("aes-256-gcm", aesKey(secret), iv);
    decipher.setAAD(Buffer.from(purpose, "utf8"));
    decipher.setAuthTag(tag);
    const json = Buffer.concat([decipher.update(ciphertext), decipher.final()]).toString("utf8");
    return JSON.parse(json) as unknown;
  } catch {
    return null;
  }
}

function unseal(purpose: string, raw: string, secret: string): OpenedSeal | null {
  if (raw.startsWith("v2.")) {
    const value = unsealV2(purpose, raw, secret);
    return value === null ? null : { legacy: false, value };
  }
  if (raw.startsWith("v1.")) {
    const value = unsealV1(purpose, raw, secret);
    return value === null ? null : { legacy: true, value };
  }
  return null;
}

/** True when the cookie is still the readable v1 HMAC seal and should be rewritten as v2. */
export function isLegacyPlaintextSeal(raw: string): boolean {
  return raw.startsWith("v1.");
}

export function sealSession(payload: SessionPayload, secret: string): string {
  return seal("session", payload, secret);
}

function resolveIssuedAt(raw: unknown, expiresAt: number, legacy: boolean, now: number): number | null {
  if (typeof raw === "number" && Number.isFinite(raw)) {
    if (raw > now + 60_000) return null;
    return raw;
  }
  // v1 seals have no issuedAt. Pin the absolute end to the stored access-token
  // expiry so reading the cookie cannot start a fresh 12h window.
  if (!legacy || !Number.isFinite(expiresAt)) return null;
  return expiresAt - SESSION_TTL_SECONDS * 1000;
}

export function openSession(raw: string, secret: string, now = Date.now()): SessionPayload | null {
  const opened = unseal("session", raw, secret);
  if (!opened || !isRecord(opened.value)) return null;
  const parsed = opened.value;
  const { accessToken, subject, expiresAt, refreshToken, email } = parsed;
  if (typeof accessToken !== "string" || accessToken.length < 10 || accessToken.length > 20_000) return null;
  if (typeof subject !== "string" || subject.length < 1 || subject.length > 256) return null;
  if (typeof expiresAt !== "number" || !Number.isFinite(expiresAt)) return null;
  const issuedAt = resolveIssuedAt(parsed.issuedAt, expiresAt, opened.legacy, now);
  if (issuedAt === null || now >= issuedAt + SESSION_TTL_SECONDS * 1000) return null;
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
    issuedAt,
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
  const opened = unseal("pkce", raw, secret);
  if (!opened || !isRecord(opened.value)) return null;
  const { verifier, state, nonce } = opened.value;
  if (typeof verifier !== "string" || verifier.length < 43 || verifier.length > 128) return null;
  if (typeof state !== "string" || state.length < 16 || state.length > 128) return null;
  if (typeof nonce !== "string" || nonce.length < 16 || nonce.length > 128) return null;
  return { verifier, state, nonce };
}

export function codeChallengeS256(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}

export function newPkce(): { verifier: string; challenge: string; state: string; nonce: string } {
  const verifier = randomBytes(32).toString("base64url");
  const state = randomBytes(16).toString("base64url");
  const nonce = randomBytes(16).toString("base64url");
  return { verifier, challenge: codeChallengeS256(verifier), state, nonce };
}

export function absoluteSessionEnd(session: SessionPayload): number {
  return session.issuedAt + SESSION_TTL_SECONDS * 1000;
}

/** A refresh token keeps the session usable after the access token expires, until the absolute end. */
export function sessionIsActive(session: SessionPayload, now = Date.now()): boolean {
  if (now >= absoluteSessionEnd(session)) return false;
  if (session.refreshToken) return true;
  return session.expiresAt > now;
}

export function sessionCookieMaxAge(session: SessionPayload, now = Date.now()): number {
  const absoluteLeft = Math.floor((absoluteSessionEnd(session) - now) / 1000);
  if (absoluteLeft <= 0) return 0;
  if (session.refreshToken) return Math.min(SESSION_TTL_SECONDS, absoluteLeft);
  return Math.min(absoluteLeft, Math.max(30, Math.floor((session.expiresAt - now) / 1000)));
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
 * Optional demo-only overlay from HEIMDALL_UI_OWNER_MAP (`sub:owner-a|owner-b`).
 * Production owner lists come from GET /api/v1/me — unknown subjects get [].
 */
export function ownersForSubject(
  subject: string,
  env: { ownerMap?: string } = {},
): string[] {
  const mapRaw = env.ownerMap ?? process.env.HEIMDALL_UI_OWNER_MAP ?? "";
  if (!mapRaw) return [];
  for (const entry of mapRaw.split(",")) {
    const splitAt = entry.indexOf(":");
    if (splitAt <= 0) continue;
    const sub = entry.slice(0, splitAt).trim();
    const owners = entry.slice(splitAt + 1);
    if (sub === subject) {
      return parseOwnerList(owners.split("|"));
    }
  }
  return [];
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
