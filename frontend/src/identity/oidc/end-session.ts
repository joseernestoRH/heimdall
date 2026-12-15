import { oidcConfig } from "./config";
import { readJsonLimited } from "./refresh";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hostOf(raw: string): string | null {
  try {
    return new URL(raw).host;
  } catch {
    return null;
  }
}

/** Accepts an end_session URL only when its host is one of the configured issuers. */
export function acceptedEndSession(value: string, issuers: string[]): string | null {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return null;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return null;
  if (url.username || url.password) return null;
  const hosts = new Set(issuers.map((issuer) => hostOf(issuer)).filter((host): host is string => Boolean(host)));
  if (!hosts.has(url.host)) return null;
  return url.toString();
}

const cache = new Map<string, { at: number; endpoint: string }>();

export function clearEndSessionCache(): void {
  cache.clear();
}

/**
 * Resolves the RP-initiated logout URL.
 * Discovery wins. If the document has no end_session_endpoint, returns null.
 * If discovery cannot be reached, falls back to Keycloak's protocol logout path.
 */
export async function resolveEndSession(): Promise<string | null> {
  const cfg = oidcConfig();
  const issuers = [cfg.issuer, cfg.issuerInternal].filter(Boolean);
  if (!cfg.issuerInternal) return null;
  const hit = cache.get(cfg.issuerInternal);
  if (hit && Date.now() - hit.at < 5 * 60_000) return hit.endpoint;
  try {
    const res = await fetch(`${cfg.issuerInternal}/.well-known/openid-configuration`, {
      headers: { accept: "application/json" },
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(4_000),
    });
    if (res.ok) {
      const json = await readJsonLimited(res);
      if (isRecord(json) && typeof json.end_session_endpoint === "string") {
        const endpoint = acceptedEndSession(json.end_session_endpoint, issuers);
        if (endpoint) {
          cache.set(cfg.issuerInternal, { at: Date.now(), endpoint });
          return endpoint;
        }
      }
      return null;
    }
  } catch {
    /* Discovery failed; try the Keycloak path on the browser-facing issuer. */
  }
  return acceptedEndSession(`${cfg.issuer}/protocol/openid-connect/logout`, issuers);
}
