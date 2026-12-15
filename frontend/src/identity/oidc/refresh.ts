import { oidcConfig } from "./config";
import { claimString, decodeJwtPayload, type SessionPayload } from "./seal";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export async function readJsonLimited(res: Response, max = 65_536): Promise<unknown> {
  const declared = Number(res.headers.get("content-length") ?? "");
  if (Number.isFinite(declared) && declared > max) throw new Error("response too large");
  const buf = await res.arrayBuffer();
  if (buf.byteLength > max) throw new Error("response too large");
  return JSON.parse(new TextDecoder().decode(buf)) as unknown;
}

/** Exchanges a refresh token. Returns null on failure and does not log token material. */
export async function refreshSession(session: SessionPayload): Promise<SessionPayload | null> {
  if (!session.refreshToken) return null;
  const { issuerInternal, clientId } = oidcConfig();
  if (!issuerInternal) return null;
  try {
    const body = new URLSearchParams({
      grant_type: "refresh_token",
      client_id: clientId,
      refresh_token: session.refreshToken,
    });
    const res = await fetch(`${issuerInternal}/protocol/openid-connect/token`, {
      method: "POST",
      headers: { accept: "application/json", "content-type": "application/x-www-form-urlencoded" },
      body,
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(10_000),
    });
    if (!res.ok) return null;
    const json = await readJsonLimited(res);
    if (!isRecord(json) || typeof json.access_token !== "string") return null;
    if (json.access_token.length < 10 || json.access_token.length > 20_000) return null;
    const claims = decodeJwtPayload(json.access_token);
    const sub = claimString(claims, "sub", 256);
    if (sub && sub !== session.subject) return null;
    const email = claimString(claims, "email", 320) ?? session.email;
    const rotated =
      typeof json.refresh_token === "string" && json.refresh_token.length > 0 && json.refresh_token.length <= 20_000
        ? json.refresh_token
        : session.refreshToken;
    let expiresIn = 300;
    if (typeof json.expires_in === "number" && Number.isFinite(json.expires_in)) {
      expiresIn = Math.min(86_400, Math.max(30, Math.floor(json.expires_in)));
    }
    return {
      ...session,
      accessToken: json.access_token,
      refreshToken: rotated,
      expiresAt: Date.now() + expiresIn * 1000,
      ...(email ? { email } : {}),
    };
  } catch {
    return null;
  }
}
