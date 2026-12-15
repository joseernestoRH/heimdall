import { ownerIdSchema } from "@/identity/identity-schema";

export const EXPECTED_OWNER_HEADER = "X-Heimdall-Expected-Owner";

export type ExpectedOwnerResult =
  | { ok: true; expected: string }
  | { ok: false; status: number; code: string; message: string };

/**
 * Every proxied API call must carry a valid Expected-Owner header that matches
 * the development cookie. Missing, empty, malformed and mismatched values are
 * rejected (identity-switch race guard — not authorization).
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
      message: "X-Heimdall-Expected-Owner is not a valid development identity.",
    };
  }
  if (expected.data !== cookieOwnerId) {
    return {
      ok: false,
      status: 409,
      code: "identity_mismatch",
      message: "Request identity does not match the development cookie. Refresh and try again.",
    };
  }
  return { ok: true, expected: expected.data };
}
