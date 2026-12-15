/** Runtime OIDC settings (server-only). */

export function authMode(): "dev" | "oidc" | "none" {
  const raw = (process.env.HEIMDALL_AUTH_MODE ?? "").trim().toLowerCase();
  if (raw === "oidc") return "oidc";
  if (raw === "dev") return "dev";
  if (process.env.NODE_ENV !== "production") return "dev";
  return "none";
}

export function oidcConfig() {
  const issuer = (process.env.HEIMDALL_OIDC_ISSUER ?? "").replace(/\/$/, "");
  // Server-side token exchange from Compose uses the internal Keycloak DNS name.
  const issuerInternal = (
    process.env.HEIMDALL_OIDC_ISSUER_INTERNAL ??
    process.env.HEIMDALL_OIDC_ISSUER ??
    ""
  ).replace(/\/$/, "");
  const clientId = process.env.HEIMDALL_OIDC_CLIENT_ID ?? "heimdall-console";
  const redirectUri =
    process.env.HEIMDALL_OIDC_REDIRECT_URI ?? "http://localhost:3000/api/auth/callback";
  const postLogout =
    process.env.HEIMDALL_OIDC_POST_LOGOUT_REDIRECT_URI ?? "http://localhost:3000/";
  const secret = process.env.HEIMDALL_SESSION_SECRET ?? "";
  return { issuer, issuerInternal, clientId, redirectUri, postLogout, secret };
}

export function oidcReady(): boolean {
  const c = oidcConfig();
  return authMode() === "oidc" && Boolean(c.issuer && c.clientId && c.secret && c.redirectUri);
}
