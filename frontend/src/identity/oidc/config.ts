/** Runtime OIDC settings (server-only). */

interface OidcEnv {
  NODE_ENV?: string;
  HEIMDALL_AUTH_MODE?: string;
  HEIMDALL_OIDC_ISSUER?: string;
  HEIMDALL_OIDC_ISSUER_INTERNAL?: string;
  HEIMDALL_OIDC_CLIENT_ID?: string;
  HEIMDALL_OIDC_CLIENT_SECRET?: string;
  HEIMDALL_OIDC_CLIENT_AUTH?: string;
  HEIMDALL_OIDC_REDIRECT_URI?: string;
  HEIMDALL_OIDC_POST_LOGOUT_REDIRECT_URI?: string;
  HEIMDALL_SESSION_SECRET?: string;
}

export type ClientAuth = "none" | "client_secret_post" | "unsupported";

export interface OidcConfig {
  issuer: string;
  issuerInternal: string;
  clientId: string;
  clientSecret: string;
  clientAuth: ClientAuth;
  redirectUri: string;
  postLogout: string;
  secret: string;
}

export function authMode(env: OidcEnv = process.env): "dev" | "oidc" | "none" {
  const raw = (env.HEIMDALL_AUTH_MODE ?? "").trim().toLowerCase();
  if (raw === "oidc") return "oidc";
  // Development stub stays on non-production runtimes (unset or dev).
  // A production image stays blocked unless OIDC is selected.
  if (env.NODE_ENV === "production") return "none";
  return "dev";
}

function isHttpUrl(raw: string): boolean {
  try {
    const url = new URL(raw);
    return (url.protocol === "http:" || url.protocol === "https:") && !url.username && !url.password;
  } catch {
    return false;
  }
}

function resolveClientAuth(requestedRaw: string | undefined, clientSecret: string): ClientAuth {
  const requested = (requestedRaw ?? "").trim().toLowerCase();
  if (requested && requested !== "none" && requested !== "client_secret_post") return "unsupported";
  // A configured secret, or an explicit client_secret_post selection, is a confidential client.
  if (requested === "client_secret_post" || clientSecret.length > 0) return "client_secret_post";
  return "none";
}

export function oidcConfig(env: OidcEnv = process.env): OidcConfig {
  const issuer = (env.HEIMDALL_OIDC_ISSUER ?? "").replace(/\/$/, "");
  // Server-side discovery and token calls from Compose use the internal Keycloak DNS name.
  const issuerInternal = (env.HEIMDALL_OIDC_ISSUER_INTERNAL ?? env.HEIMDALL_OIDC_ISSUER ?? "").replace(/\/$/, "");
  const clientId = env.HEIMDALL_OIDC_CLIENT_ID ?? "heimdall-console";
  const clientSecret = (env.HEIMDALL_OIDC_CLIENT_SECRET ?? "").trim();
  const clientAuth = resolveClientAuth(env.HEIMDALL_OIDC_CLIENT_AUTH, clientSecret);
  const redirectUri = env.HEIMDALL_OIDC_REDIRECT_URI ?? "http://localhost:3000/api/auth/callback";
  const postLogout = env.HEIMDALL_OIDC_POST_LOGOUT_REDIRECT_URI ?? "http://localhost:3000/";
  const secret = env.HEIMDALL_SESSION_SECRET ?? "";
  return { issuer, issuerInternal, clientId, clientSecret, clientAuth, redirectUri, postLogout, secret };
}

export function oidcReady(env: OidcEnv = process.env): boolean {
  const c = oidcConfig(env);
  return (
    authMode(env) === "oidc" &&
    isHttpUrl(c.issuer) &&
    isHttpUrl(c.issuerInternal) &&
    isHttpUrl(c.redirectUri) &&
    Boolean(c.clientId) &&
    c.secret.length >= 16 &&
    c.clientAuth !== "unsupported" &&
    (c.clientAuth !== "client_secret_post" || c.clientSecret.length >= 16)
  );
}

/**
 * Browser-facing origin for OIDC redirects. Prefer the configured redirect URI
 * over `req.nextUrl.origin` — Docker images set `HOSTNAME=0.0.0.0` for bind,
 * which can poison absolute redirects and break Playwright on localhost.
 */
export function publicOrigin(cfg: Pick<OidcConfig, "redirectUri"> = oidcConfig()): string {
  return new URL(cfg.redirectUri).origin;
}
