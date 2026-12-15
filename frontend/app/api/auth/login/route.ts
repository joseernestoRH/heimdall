import { type NextRequest, NextResponse } from "next/server";
import { oidcConfig, oidcReady, publicOrigin } from "@/identity/oidc/config";
import { loadDiscovery } from "@/identity/oidc/discovery";
import { cookieOpts, newPkce, PKCE_COOKIE, sealPkce } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

function configErrorRedirect(cfg = oidcConfig()) {
  return NextResponse.redirect(new URL("/login?error=config", publicOrigin(cfg)));
}

export async function GET(_req: NextRequest) {
  if (!oidcReady()) {
    return configErrorRedirect();
  }
  const cfg = oidcConfig();
  const doc = await loadDiscovery(cfg);
  if (!doc) {
    return configErrorRedirect(cfg);
  }
  let url: URL;
  try {
    url = new URL(doc.authorizationEndpoint);
  } catch {
    return configErrorRedirect(cfg);
  }
  const pkce = newPkce();
  url.searchParams.set("client_id", cfg.clientId);
  url.searchParams.set("redirect_uri", cfg.redirectUri);
  url.searchParams.set("response_type", "code");
  url.searchParams.set("scope", "openid email profile");
  url.searchParams.set("state", pkce.state);
  url.searchParams.set("code_challenge", pkce.challenge);
  url.searchParams.set("code_challenge_method", "S256");
  url.searchParams.set("nonce", pkce.nonce);

  const res = NextResponse.redirect(url);
  res.cookies.set(
    PKCE_COOKIE,
    sealPkce({ verifier: pkce.verifier, state: pkce.state, nonce: pkce.nonce }, cfg.secret),
    cookieOpts(600),
  );
  return res;
}
