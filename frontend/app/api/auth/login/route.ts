import { NextResponse } from "next/server";
import { oidcConfig, oidcReady } from "@/identity/oidc/config";
import { cookieOpts, newPkce, PKCE_COOKIE } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";

export async function GET() {
  if (!oidcReady()) {
    return NextResponse.json({ error: "oidc_not_configured" }, { status: 503 });
  }
  const { issuer, clientId, redirectUri } = oidcConfig();
  const pkce = newPkce();
  const url = new URL(`${issuer}/protocol/openid-connect/auth`);
  url.searchParams.set("client_id", clientId);
  url.searchParams.set("redirect_uri", redirectUri);
  url.searchParams.set("response_type", "code");
  url.searchParams.set("scope", "openid email profile");
  url.searchParams.set("state", pkce.state);
  url.searchParams.set("code_challenge", pkce.challenge);
  url.searchParams.set("code_challenge_method", "S256");

  const res = NextResponse.redirect(url);
  res.cookies.set(
    PKCE_COOKIE,
    JSON.stringify({ verifier: pkce.verifier, state: pkce.state }),
    cookieOpts(600),
  );
  return res;
}
