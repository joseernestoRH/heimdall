import { validateOidcUpstream } from "@/lib/proxyUpstream";
import type { LoginErrorCode } from "./login-errors";
import { isRecord, readJsonLimited } from "./limited-json";
import { parseOwnerList } from "./seal";

export type MembershipLookup =
  | { ok: true; owners: string[] }
  | { ok: false; code: LoginErrorCode };

/**
 * Loads owner grants for the authenticated subject.
 * GET {HEIMDALL_API_PROXY}/api/v1/me with the bearer access token.
 * The body is `{ subject, email?, owners: [{ ownerId, role }] }`.
 * An empty list, a subject mismatch, or a failed lookup is a denial.
 * HEIMDALL_UI_OWNER_MAP is not applied here.
 */
export async function fetchMembershipOwners(accessToken: string, subject: string): Promise<MembershipLookup> {
  if (accessToken.length < 10 || subject.length < 1) return { ok: false, code: "no_membership" };
  let target: URL;
  try {
    const upstream = validateOidcUpstream(process.env.HEIMDALL_API_PROXY ?? "http://127.0.0.1:8080");
    target = new URL("/api/v1/me", upstream);
  } catch {
    return { ok: false, code: "config" };
  }
  try {
    const res = await fetch(target, {
      headers: { accept: "application/json", authorization: `Bearer ${accessToken}` },
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(10_000),
    });
    if (!res.ok) return { ok: false, code: "no_membership" };
    const owners = ownersFromMe(await readJsonLimited(res), subject);
    if (!owners) return { ok: false, code: "no_membership" };
    return { ok: true, owners };
  } catch {
    return { ok: false, code: "no_membership" };
  }
}

function ownersFromMe(json: unknown, subject: string): string[] | null {
  if (!isRecord(json) || json.subject !== subject || !Array.isArray(json.owners)) return null;
  const ids: string[] = [];
  for (const item of json.owners) {
    if (isRecord(item) && typeof item.ownerId === "string") ids.push(item.ownerId);
  }
  const owners = parseOwnerList(ids);
  return owners.length > 0 ? owners : null;
}
