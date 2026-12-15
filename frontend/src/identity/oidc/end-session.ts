import { oidcConfig } from "./config";
import { clearDiscoveryCache, loadDiscovery } from "./discovery";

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

export function clearEndSessionCache(): void {
  clearDiscoveryCache();
}

/**
 * Resolves the RP-initiated logout URL from discovery (browser-facing host).
 * If discovery cannot be reached, falls back to the Keycloak logout path on the public issuer.
 */
export async function resolveEndSession(): Promise<string | null> {
  const cfg = oidcConfig();
  const issuers = [cfg.issuer, cfg.issuerInternal].filter(Boolean);
  if (!cfg.issuer && !cfg.issuerInternal) return null;
  const doc = await loadDiscovery(cfg);
  if (doc?.endSessionEndpoint) return doc.endSessionEndpoint;
  if (!cfg.issuer) return null;
  return acceptedEndSession(`${cfg.issuer}/protocol/openid-connect/logout`, issuers);
}
