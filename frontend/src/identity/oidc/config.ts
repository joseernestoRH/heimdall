/** Runtime OIDC settings (server-only). */

interface OidcEnv {
  NODE_ENV?: string;
  HEIMDALL_AUTH_MODE?: string;
  HEIMDALL_OIDC_ISSUER?: string;
  HEIMDALL_OIDC_ISSUER_INTERNAL?: string;
  HEIMDALL_OIDC_CLIENT_ID?: string;
  HEIMDALL_OIDC_REDIRECT_URI?: string;
  HEIMDALL_OIDC_POST_LOGOUT_REDIRECT_URI?: string;
  HEIMDALL_SESSION_SECRET?: string;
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

export function oidcConfig(env: OidcEnv = process.env) {
  const issuer = (env.HEIMDALL_OIDC_ISSUER ?? "").replace(/\/$/, "");
  // Server-side token exchange from Compose uses the internal Keycloak DNS name.
  const issuerInternal = (env.HEIMDALL_OIDC_ISSUER_INTERNAL ?? env.HEIMDALL_OIDC_ISSUER ?? "").replace(/\/$/, "");
  const clientId = env.HEIMDALL_OIDC_CLIENT_ID ?? "heimdall-console";
  const redirectUri = env.HEIMDALL_OIDC_REDIRECT_URI ?? "http://localhost:3000/api/auth/callback";
  const postLogout = env.HEIMDALL_OIDC_POST_LOGOUT_REDIRECT_URI ?? "http://localhost:3000/";
  const secret = env.HEIMDALL_SESSION_SECRET ?? "";
  return { issuer, issuerInternal, clientId, redirectUri, postLogout, secret };
}

export function oidcReady(env: OidcEnv = process.env): boolean {
  const c = oidcConfig(env);
  return (
    authMode(env) === "oidc" &&
    isHttpUrl(c.issuer) &&
    isHttpUrl(c.issuerInternal) &&
    isHttpUrl(c.redirectUri) &&
    Boolean(c.clientId) &&
    c.secret.length >= 16
  );
}
