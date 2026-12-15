"use server";

import { cookies } from "next/headers";
import { ownerIdSchema } from "./identity-schema";
import { DEFAULT_DEV_OWNER, DEV_OWNER_COOKIE } from "./dev-cookie";

/**
 * Sets the development owner cookie. No-op / rejected outside development.
 * The same-origin API proxy reads this cookie and injects X-Heimdall-Owner-Id;
 * the client never sends the header itself for browser traffic.
 */
export async function switchDevOwner(raw: string): Promise<{ ok: true; ownerId: string } | { ok: false; message: string }> {
  if (process.env.NODE_ENV === "production") {
    return { ok: false, message: "Development identity is not available in production." };
  }
  const parsed = ownerIdSchema.safeParse(raw);
  if (!parsed.success) {
    return { ok: false, message: parsed.error.issues[0]?.message ?? "Invalid identity." };
  }
  const jar = await cookies();
  jar.set(DEV_OWNER_COOKIE, parsed.data, {
    httpOnly: true,
    sameSite: "lax",
    path: "/",
    // Local loopback only in development; Secure would break http://127.0.0.1.
    secure: false,
  });
  return { ok: true, ownerId: parsed.data };
}

export async function readDevOwner(): Promise<string> {
  if (process.env.NODE_ENV === "production") return "";
  const jar = await cookies();
  const value = jar.get(DEV_OWNER_COOKIE)?.value;
  const parsed = ownerIdSchema.safeParse(value);
  return parsed.success ? parsed.data : DEFAULT_DEV_OWNER;
}
