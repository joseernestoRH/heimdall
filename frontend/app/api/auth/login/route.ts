import { type NextRequest, NextResponse } from "next/server";
import { oidcConfig, oidcReady } from "@/identity/oidc/config";
import { cookieOpts, newPkce, PKCE_COOKIE, sealPkce } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

export async function GET(req: NextRequest) {
  if (!oidcReady()) {
    return NextResponse.redirect(new URL("/login?error=config", req.nextUrl.origin));
  }
  const { issuer, clientId, redirectUri, secret } = oidcConfig();
  let url: URL;
  try {
    url = new URL(`${issuer}/protocol/openid-connect/auth`);
  } catch {
    return NextResponse.redirect(new URL("/login?error=config", req.nextUrl.origin));
  }
  const pkce = newPkce();
  url.searchParams.set("client_id", clientId);
  url.searchParams.set("redirect_uri", redirectUri);
  url.searchParams.set("response_type", "code");
  url.searchParams.set("scope", "openid email profile");
  url.searchParams.set("state", pkce.state);
  url.searchParams.set("code_challenge", pkce.challenge);
  url.searchParams.set("code_challenge_method", "S256");

  const res = NextResponse.redirect(url);
  res.cookies.set(PKCE_COOKIE, sealPkce({ verifier: pkce.verifier, state: pkce.state }, secret), cookieOpts(600));
  return res;
}
