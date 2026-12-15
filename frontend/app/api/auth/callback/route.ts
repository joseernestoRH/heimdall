import { type NextRequest, NextResponse } from "next/server";
import { oidcConfig, oidcReady } from "@/identity/oidc/config";
import type { LoginErrorCode } from "@/identity/oidc/login-errors";
import { readJsonLimited } from "@/identity/oidc/refresh";
import {
  claimString,
  clearPkceCookie,
  decodeJwtPayload,
  openPkce,
  ownersForSubject,
  PKCE_COOKIE,
  readNamed,
  safeEqual,
  sealSession,
  SESSION_COOKIE,
  sessionCookieMaxAge,
  writeNamed,
} from "@/identity/oidc/session";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

function fail(req: NextRequest, code: LoginErrorCode): NextResponse {
  const res = NextResponse.redirect(new URL(`/login?error=${code}`, req.nextUrl.origin));
  clearPkceCookie(res.cookies);
  return res;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export async function GET(req: NextRequest) {
  if (!oidcReady()) return fail(req, "config");
  if (req.nextUrl.searchParams.get("error")) return fail(req, "provider");

  const code = req.nextUrl.searchParams.get("code");
  const state = req.nextUrl.searchParams.get("state");
  if (!code) return fail(req, "missing_code");
  if (!state || state.length > 128 || code.length > 2048) return fail(req, "state_mismatch");

  const { issuerInternal, clientId, redirectUri, secret } = oidcConfig();
  const pkceRaw = readNamed(req.cookies, PKCE_COOKIE);
  if (!pkceRaw) return fail(req, "missing_pkce");
  const pkce = openPkce(pkceRaw, secret);
  if (!pkce) return fail(req, "bad_pkce");
  if (!safeEqual(pkce.state, state)) return fail(req, "state_mismatch");

  const body = new URLSearchParams({
    grant_type: "authorization_code",
    client_id: clientId,
    code,
    redirect_uri: redirectUri,
    code_verifier: pkce.verifier,
  });

  let tokenJson: unknown;
  try {
    const tokenRes = await fetch(`${issuerInternal}/protocol/openid-connect/token`, {
      method: "POST",
      headers: { accept: "application/json", "content-type": "application/x-www-form-urlencoded" },
      body,
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(10_000),
    });
    if (!tokenRes.ok) return fail(req, "token_exchange");
    tokenJson = await readJsonLimited(tokenRes);
  } catch {
    return fail(req, "token_exchange");
  }

  if (!isRecord(tokenJson) || typeof tokenJson.access_token !== "string") return fail(req, "token_exchange");
  const accessToken = tokenJson.access_token;
  if (accessToken.length < 10 || accessToken.length > 20_000) return fail(req, "token_exchange");
  const refreshToken =
    typeof tokenJson.refresh_token === "string" &&
    tokenJson.refresh_token.length > 0 &&
    tokenJson.refresh_token.length <= 20_000
      ? tokenJson.refresh_token
      : undefined;
  const idToken = typeof tokenJson.id_token === "string" ? tokenJson.id_token : undefined;
  const accessClaims = decodeJwtPayload(accessToken);
  const idClaims = idToken ? decodeJwtPayload(idToken) : null;
  const subject = claimString(accessClaims, "sub", 256) ?? claimString(idClaims, "sub", 256);
  if (!subject) return fail(req, "no_sub");
  const email = claimString(accessClaims, "email", 320) ?? claimString(idClaims, "email", 320);
  const owners = ownersForSubject(subject);
  const ownerId = owners[0] ?? "owner-a";
  let expiresIn = 300;
  if (typeof tokenJson.expires_in === "number" && Number.isFinite(tokenJson.expires_in)) {
    expiresIn = Math.min(86_400, Math.max(30, Math.floor(tokenJson.expires_in)));
  }
  const session = {
    accessToken,
    ...(refreshToken ? { refreshToken } : {}),
    expiresAt: Date.now() + expiresIn * 1000,
    subject,
    ...(email ? { email } : {}),
    ownerId,
    owners,
  };

  const res = NextResponse.redirect(new URL("/", req.nextUrl.origin));
  writeNamed(res.cookies, SESSION_COOKIE, sealSession(session, secret), sessionCookieMaxAge(session));
  clearPkceCookie(res.cookies);
  return res;
}
