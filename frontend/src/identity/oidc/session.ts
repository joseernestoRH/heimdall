import { createHash, createHmac, randomBytes, timingSafeEqual } from "node:crypto";
import { cookies } from "next/headers";
import { oidcConfig } from "./config";

export const SESSION_COOKIE = "heimdall.session";
export const PKCE_COOKIE = "heimdall.oidc.pkce";

export interface SessionPayload {
  accessToken: string;
  refreshToken?: string;
  expiresAt: number;
  subject: string;
  email?: string;
  ownerId: string;
  owners: string[];
}

function b64url(buf: Buffer): string {
  return buf.toString("base64url");
}

function sign(body: string, secret: string): string {
  return createHmac("sha256", secret).update(body).digest("base64url");
}

export function sealSession(payload: SessionPayload, secret: string): string {
  const body = b64url(Buffer.from(JSON.stringify(payload), "utf8"));
  return `${body}.${sign(body, secret)}`;
}

export function openSession(raw: string, secret: string): SessionPayload | null {
  const parts = raw.split(".");
  if (parts.length !== 2) return null;
  const body = parts[0];
  const sig = parts[1];
  if (!body || !sig) return null;
  const expect = sign(body, secret);
  const a = Buffer.from(sig);
  const b = Buffer.from(expect);
  if (a.length !== b.length || !timingSafeEqual(a, b)) return null;
  try {
    const json = JSON.parse(Buffer.from(body, "base64url").toString("utf8")) as SessionPayload;
    if (!json.accessToken || !json.subject || !json.ownerId || !json.expiresAt) return null;
    if (Date.now() >= json.expiresAt) return null;
    return json;
  } catch {
    return null;
  }
}

export async function readSession(): Promise<SessionPayload | null> {
  const { secret } = oidcConfig();
  if (!secret) return null;
  const jar = await cookies();
  const raw = jar.get(SESSION_COOKIE)?.value;
  if (!raw) return null;
  return openSession(raw, secret);
}

export function newPkce(): { verifier: string; challenge: string; state: string } {
  const verifier = b64url(randomBytes(32));
  const state = b64url(randomBytes(16));
  const challenge = b64url(createHash("sha256").update(verifier).digest());
  return { verifier, challenge, state };
}

export function cookieOpts(maxAge: number) {
  return {
    httpOnly: true,
    secure: process.env.NODE_ENV === "production",
    sameSite: "lax" as const,
    path: "/",
    maxAge,
  };
}

/** Decode JWT payload without verification (display/subject only; API verifies). */
export function decodeJwtPayload(token: string): Record<string, unknown> | null {
  const parts = token.split(".");
  const payload = parts[1];
  if (!payload) return null;
  try {
    return JSON.parse(Buffer.from(payload, "base64url").toString("utf8")) as Record<string, unknown>;
  } catch {
    return null;
  }
}

export function ownersForSubject(subject: string): string[] {
  // Demo membership mirror (API enforces real grants). Env override: HEIMDALL_UI_OWNERS=sub:owner-a|owner-b,...
  const raw = process.env.HEIMDALL_UI_OWNER_MAP ?? "";
  if (raw) {
    for (const entry of raw.split(",")) {
      const [sub, owners] = entry.split(":");
      if (sub?.trim() === subject) {
        return (owners ?? "")
          .split("|")
          .map((o) => o.trim())
          .filter(Boolean);
      }
    }
  }
  switch (subject) {
    case "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa":
      return ["owner-a"];
    case "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb":
      return ["owner-b"];
    case "cccccccc-cccc-cccc-cccc-cccccccccccc":
    case "dddddddd-dddd-dddd-dddd-dddddddddddd":
      return ["owner-a"];
    default:
      return ["owner-a"];
  }
}
