import { ownerIdSchema } from "@/identity/identity-schema";

export const EXPECTED_OWNER_HEADER = "X-Heimdall-Expected-Owner";

export type ExpectedOwnerResult =
  | { ok: true; expected: string }
  | { ok: false; status: number; code: string; message: string };

/**
 * Every proxied API call must carry a valid Expected-Owner header that matches
 * the server session (development cookie or OIDC owner). Missing, empty,
 * malformed and mismatched values are rejected (identity-switch race guard —
 * not authorization).
 */
export function requireExpectedOwner(headerValue: string | null, cookieOwnerId: string): ExpectedOwnerResult {
  if (headerValue === null || headerValue.trim() === "") {
    return {
      ok: false,
      status: 409,
      code: "identity_required",
      message: "X-Heimdall-Expected-Owner is required on every API request.",
    };
  }
  const expected = ownerIdSchema.safeParse(headerValue);
  if (!expected.success) {
    return {
      ok: false,
      status: 409,
      code: "identity_invalid",
      message: "X-Heimdall-Expected-Owner is not a valid owner id.",
    };
  }
  if (expected.data !== cookieOwnerId) {
    return {
      ok: false,
      status: 409,
      code: "identity_mismatch",
      message: "Request identity does not match the signed-in owner. Refresh and try again.",
    };
  }
  return { ok: true, expected: expected.data };
}

const FORWARDED_REQUEST_HEADERS = ["content-type", "if-match", "accept"] as const;

/**
 * Headers sent upstream. Client Authorization and owner headers are ignored;
 * the proxy injects both from the server session.
 */
export function upstreamProxyHeaders(
  incoming: { get(name: string): string | null },
  ownerId: string,
  accessToken?: string,
): Headers {
  const headers = new Headers();
  for (const name of FORWARDED_REQUEST_HEADERS) {
    const value = incoming.get(name);
    if (value) headers.set(name, value);
  }
  headers.set("X-Heimdall-Owner-Id", ownerId);
  if (accessToken) headers.set("authorization", `Bearer ${accessToken}`);
  return headers;
}
