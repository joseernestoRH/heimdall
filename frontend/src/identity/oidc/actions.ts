"use server";

import { cookies } from "next/headers";
import { ownerIdSchema } from "../identity-schema";
import { oidcConfig } from "./config";
import {
  openSession,
  readNamed,
  sealSession,
  SESSION_COOKIE,
  sessionCookieMaxAge,
  sessionIsActive,
  writeNamed,
} from "./session";

export async function switchOidcOwner(
  nextOwner: string,
): Promise<{ ok: true; ownerId: string } | { ok: false; message: string }> {
  const parsed = ownerIdSchema.safeParse(nextOwner);
  if (!parsed.success) {
    return { ok: false, message: parsed.error.issues[0]?.message ?? "Invalid owner." };
  }
  const { secret } = oidcConfig();
  if (!secret) return { ok: false, message: "OIDC session is not configured" };
  const jar = await cookies();
  const raw = readNamed(jar, SESSION_COOKIE);
  if (!raw) return { ok: false, message: "Not signed in" };
  const session = openSession(raw, secret);
  if (!session || !sessionIsActive(session)) return { ok: false, message: "Session expired" };
  if (!session.owners.includes(parsed.data)) {
    return { ok: false, message: "That owner is not available for this session." };
  }
  const next = { ...session, ownerId: parsed.data };
  writeNamed(jar, SESSION_COOKIE, sealSession(next, secret), sessionCookieMaxAge(next));
  return { ok: true, ownerId: parsed.data };
}
