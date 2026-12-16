import { type NextRequest, NextResponse } from "next/server";
import { oidcConfig, publicOrigin } from "@/identity/oidc/config";
import { resolveEndSession } from "@/identity/oidc/end-session";
import { clearPkceCookie, clearSessionCookie } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

function safeHttp(raw: string): URL | null {
  try {
    const url = new URL(raw);
    if (url.protocol !== "http:" && url.protocol !== "https:") return null;
    if (url.username || url.password) return null;
    return url;
  } catch {
    return null;
  }
}

export async function GET(_req: NextRequest) {
  const cfg = oidcConfig();
  const { clientId, postLogout } = cfg;
  const end = await resolveEndSession();
  let dest = new URL("/", publicOrigin(cfg));
  if (end) {
    try {
      const url = new URL(end);
      url.searchParams.set("client_id", clientId);
      const post = safeHttp(postLogout);
      if (post) url.searchParams.set("post_logout_redirect_uri", post.toString());
      dest = url;
    } catch {
      dest = new URL("/", publicOrigin(cfg));
    }
  }
  const res = NextResponse.redirect(dest);
  clearSessionCookie(res.cookies);
  clearPkceCookie(res.cookies);
  return res;
}
