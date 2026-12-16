import { oidcConfig } from "./config";
import { loadDiscovery } from "./discovery";
import { verifyIdToken } from "./id-token";
import { claimString, decodeJwtPayload, SESSION_TTL_SECONDS, type SessionPayload } from "./seal";
import { fetchToken } from "./token";

/** Exchanges a refresh token. Returns null on failure and does not log token material. */
export async function refreshSession(session: SessionPayload): Promise<SessionPayload | null> {
  if (!session.refreshToken) return null;
  const cfg = oidcConfig();
  if (!cfg.issuerInternal && !cfg.issuer) return null;
  const now = Date.now();
  const absoluteEnd = session.issuedAt + SESSION_TTL_SECONDS * 1000;
  if (now >= absoluteEnd) return null;
  try {
    const json = await fetchToken(cfg, {
      grant_type: "refresh_token",
      refresh_token: session.refreshToken,
    });
    if (!json || typeof json.access_token !== "string") return null;
    if (json.access_token.length < 10 || json.access_token.length > 20_000) return null;
    const claims = decodeJwtPayload(json.access_token);
    const sub = claimString(claims, "sub", 256);
    if (sub && sub !== session.subject) return null;
    let email = session.email;
    if (typeof json.id_token === "string") {
      const doc = await loadDiscovery(cfg);
      if (!doc) return null;
      const checked = await verifyIdToken(json.id_token, doc.jwksUri, {
        issuers: [cfg.issuer, cfg.issuerInternal],
        audience: cfg.clientId,
        subject: session.subject,
      });
      if (!checked.ok) return null;
      email = claimString(checked.claims, "email", 320) ?? email;
    }
    const rotated =
      typeof json.refresh_token === "string" && json.refresh_token.length > 0 && json.refresh_token.length <= 20_000
        ? json.refresh_token
        : session.refreshToken;
    let expiresIn = 300;
    if (typeof json.expires_in === "number" && Number.isFinite(json.expires_in)) {
      expiresIn = Math.min(86_400, Math.max(30, Math.floor(json.expires_in)));
    }
    const expiresAt = Math.min(now + expiresIn * 1000, absoluteEnd);
    if (expiresAt <= now) return null;
    return {
      ...session,
      accessToken: json.access_token,
      refreshToken: rotated,
      expiresAt,
      issuedAt: session.issuedAt,
      ...(email ? { email } : {}),
    };
  } catch {
    return null;
  }
}
