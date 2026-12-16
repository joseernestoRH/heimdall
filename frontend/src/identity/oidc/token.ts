import type { OidcConfig } from "./config";
import { loadDiscovery } from "./discovery";
import { isRecord, readJsonLimited } from "./limited-json";

/** Form body for the token endpoint. Adds client_secret only for a confidential client. */
export function tokenRequestBody(cfg: Pick<OidcConfig, "clientId" | "clientSecret" | "clientAuth">, fields: Record<string, string>): URLSearchParams {
  const body = new URLSearchParams({ client_id: cfg.clientId, ...fields });
  if (cfg.clientAuth === "client_secret_post" && cfg.clientSecret.length > 0) {
    body.set("client_secret", cfg.clientSecret);
  }
  return body;
}

/** Posts a grant to the discovered token endpoint. Returns null on failure and does not log the body. */
export async function fetchToken(cfg: OidcConfig, fields: Record<string, string>): Promise<Record<string, unknown> | null> {
  const doc = await loadDiscovery(cfg);
  if (!doc) return null;
  try {
    const res = await fetch(doc.tokenEndpoint, {
      method: "POST",
      headers: { accept: "application/json", "content-type": "application/x-www-form-urlencoded" },
      body: tokenRequestBody(cfg, fields),
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(10_000),
    });
    if (!res.ok) return null;
    const json = await readJsonLimited(res);
    return isRecord(json) ? json : null;
  } catch {
    return null;
  }
}
