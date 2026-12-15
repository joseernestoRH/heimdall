import { cookies } from "next/headers";
import { NextRequest, NextResponse } from "next/server";
import { oidcConfig, oidcReady } from "@/identity/oidc/config";
import {
  cookieOpts,
  decodeJwtPayload,
  ownersForSubject,
  PKCE_COOKIE,
  sealSession,
  SESSION_COOKIE,
} from "@/identity/oidc/session";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  if (!oidcReady()) {
    return NextResponse.json({ error: "oidc_not_configured" }, { status: 503 });
  }
  const { issuerInternal, clientId, redirectUri, secret } = oidcConfig();
  const code = req.nextUrl.searchParams.get("code");
  const state = req.nextUrl.searchParams.get("state");
  if (!code || !state) {
    return NextResponse.redirect(new URL("/login?error=missing_code", req.url));
  }

  const jar = await cookies();
  const pkceRaw = jar.get(PKCE_COOKIE)?.value;
  if (!pkceRaw) {
    return NextResponse.redirect(new URL("/login?error=missing_pkce", req.url));
  }
  let pkce: { verifier: string; state: string };
  try {
    pkce = JSON.parse(pkceRaw) as { verifier: string; state: string };
  } catch {
    return NextResponse.redirect(new URL("/login?error=bad_pkce", req.url));
  }
  if (pkce.state !== state) {
    return NextResponse.redirect(new URL("/login?error=state_mismatch", req.url));
  }

  const body = new URLSearchParams({
    grant_type: "authorization_code",
    client_id: clientId,
    code,
    redirect_uri: redirectUri,
    code_verifier: pkce.verifier,
  });
  const tokenRes = await fetch(`${issuerInternal}/protocol/openid-connect/token`, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body,
    cache: "no-store",
  });
  if (!tokenRes.ok) {
    return NextResponse.redirect(new URL("/login?error=token_exchange", req.url));
  }
  const tokens = (await tokenRes.json()) as {
    access_token: string;
    refresh_token?: string;
    expires_in?: number;
  };
  const claims = decodeJwtPayload(tokens.access_token);
  const subject = typeof claims?.sub === "string" ? claims.sub : "";
  if (!subject) {
    return NextResponse.redirect(new URL("/login?error=no_sub", req.url));
  }
  const email = typeof claims?.email === "string" ? claims.email : undefined;
  const owners = ownersForSubject(subject);
  const ownerId = owners[0] ?? "owner-a";
  const expiresAt = Date.now() + Math.max(30, tokens.expires_in ?? 300) * 1000;

  const sealed = sealSession(
    {
      accessToken: tokens.access_token,
      refreshToken: tokens.refresh_token,
      expiresAt,
      subject,
      email,
      ownerId,
      owners,
    },
    secret,
  );

  const res = NextResponse.redirect(new URL("/", req.url));
  res.cookies.set(SESSION_COOKIE, sealed, cookieOpts(Math.max(60, tokens.expires_in ?? 300)));
  res.cookies.set(PKCE_COOKIE, "", { ...cookieOpts(0), maxAge: 0 });
  return res;
}
