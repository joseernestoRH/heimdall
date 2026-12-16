import { type NextRequest, NextResponse } from "next/server";
import { oidcConfig, oidcReady, publicOrigin } from "@/identity/oidc/config";
import { loadDiscovery } from "@/identity/oidc/discovery";
import { verifyIdToken } from "@/identity/oidc/id-token";
import type { LoginErrorCode } from "@/identity/oidc/login-errors";
import { fetchMembershipOwners } from "@/identity/oidc/memberships";
import {
  claimString,
  clearPkceCookie,
  decodeJwtPayload,
  openPkce,
  PKCE_COOKIE,
  readNamed,
  safeEqual,
  sealSession,
  SESSION_COOKIE,
  SESSION_TTL_SECONDS,
  sessionCookieMaxAge,
  writeNamed,
} from "@/identity/oidc/session";
import { fetchToken } from "@/identity/oidc/token";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

function fail(_req: NextRequest, code: LoginErrorCode): NextResponse {
  const res = NextResponse.redirect(new URL(`/login?error=${code}`, publicOrigin()));
  clearPkceCookie(res.cookies);
  return res;
}

export async function GET(req: NextRequest) {
  if (!oidcReady()) return fail(req, "config");
  if (req.nextUrl.searchParams.get("error")) return fail(req, "provider");

  const code = req.nextUrl.searchParams.get("code");
  const state = req.nextUrl.searchParams.get("state");
  if (!code) return fail(req, "missing_code");
  if (!state || state.length > 128 || code.length > 2048) return fail(req, "state_mismatch");

  const cfg = oidcConfig();
  const pkceRaw = readNamed(req.cookies, PKCE_COOKIE);
  if (!pkceRaw) return fail(req, "missing_pkce");
  const pkce = openPkce(pkceRaw, cfg.secret);
  if (!pkce) return fail(req, "bad_pkce");
  if (!safeEqual(pkce.state, state)) return fail(req, "state_mismatch");

  const tokenJson = await fetchToken(cfg, {
    grant_type: "authorization_code",
    code,
    redirect_uri: cfg.redirectUri,
    code_verifier: pkce.verifier,
  });
  if (!tokenJson || typeof tokenJson.access_token !== "string") return fail(req, "token_exchange");
  const accessToken = tokenJson.access_token;
  if (accessToken.length < 10 || accessToken.length > 20_000) return fail(req, "token_exchange");
  const refreshToken =
    typeof tokenJson.refresh_token === "string" &&
    tokenJson.refresh_token.length > 0 &&
    tokenJson.refresh_token.length <= 20_000
      ? tokenJson.refresh_token
      : undefined;

  if (typeof tokenJson.id_token !== "string") return fail(req, "token_exchange");
  const doc = await loadDiscovery(cfg);
  if (!doc) return fail(req, "config");
  const checked = await verifyIdToken(tokenJson.id_token, doc.jwksUri, {
    issuers: [cfg.issuer, cfg.issuerInternal, doc.issuer],
    audience: cfg.clientId,
    nonce: pkce.nonce,
  });
  if (!checked.ok) return fail(req, checked.reason === "nonce_mismatch" ? "nonce_mismatch" : "id_token");

  const subject = claimString(checked.claims, "sub", 256);
  if (!subject) return fail(req, "no_sub");
  const accessSub = claimString(decodeJwtPayload(accessToken), "sub", 256);
  if (accessSub && accessSub !== subject) return fail(req, "id_token");
  const email = claimString(checked.claims, "email", 320);

  // Session owners come from the membership API. Unknown subjects are denied.
  const lookedUp = await fetchMembershipOwners(accessToken, subject);
  if (!lookedUp.ok) return fail(req, lookedUp.code);
  const owners = lookedUp.owners;
  const ownerId = owners[0];
  if (!ownerId) return fail(req, "no_membership");
  let expiresIn = 300;
  if (typeof tokenJson.expires_in === "number" && Number.isFinite(tokenJson.expires_in)) {
    expiresIn = Math.min(86_400, Math.max(30, Math.floor(tokenJson.expires_in)));
  }
  const now = Date.now();
  const session = {
    accessToken,
    ...(refreshToken ? { refreshToken } : {}),
    expiresAt: Math.min(now + expiresIn * 1000, now + SESSION_TTL_SECONDS * 1000),
    issuedAt: now,
    subject,
    ...(email ? { email } : {}),
    ownerId,
    owners,
  };

  const res = NextResponse.redirect(new URL("/", publicOrigin(cfg)));
  writeNamed(res.cookies, SESSION_COOKIE, sealSession(session, cfg.secret), sessionCookieMaxAge(session));
  clearPkceCookie(res.cookies);
  return res;
}
