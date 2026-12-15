import { NextRequest, NextResponse } from "next/server";
import { oidcConfig } from "@/identity/oidc/config";
import { cookieOpts, PKCE_COOKIE, readSession, SESSION_COOKIE } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  const { issuer, postLogout, clientId } = oidcConfig();
  await readSession();
  const res = issuer
    ? NextResponse.redirect(
        new URL(
          `${issuer}/protocol/openid-connect/logout?client_id=${encodeURIComponent(clientId)}&post_logout_redirect_uri=${encodeURIComponent(postLogout)}`,
        ),
      )
    : NextResponse.redirect(new URL("/", req.url));
  res.cookies.set(SESSION_COOKIE, "", { ...cookieOpts(0), maxAge: 0 });
  res.cookies.set(PKCE_COOKIE, "", { ...cookieOpts(0), maxAge: 0 });
  return res;
}
