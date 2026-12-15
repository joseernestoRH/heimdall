"use server";

import { cookies } from "next/headers";
import { oidcConfig } from "./config";
import { cookieOpts, openSession, sealSession, SESSION_COOKIE } from "./session";

export async function switchOidcOwner(nextOwner: string): Promise<{ ok: true; ownerId: string } | { ok: false; message: string }> {
  const { secret } = oidcConfig();
  if (!secret) return { ok: false, message: "OIDC session is not configured" };
  const jar = await cookies();
  const raw = jar.get(SESSION_COOKIE)?.value;
  if (!raw) return { ok: false, message: "Not signed in" };
  const session = openSession(raw, secret);
  if (!session) return { ok: false, message: "Session expired" };
  if (!session.owners.includes(nextOwner)) {
    return { ok: false, message: "Owner is not available for this subject" };
  }
  const next = { ...session, ownerId: nextOwner };
  const maxAge = Math.max(60, Math.floor((session.expiresAt - Date.now()) / 1000));
  jar.set(SESSION_COOKIE, sealSession(next, secret), cookieOpts(maxAge));
  return { ok: true, ownerId: nextOwner };
}
