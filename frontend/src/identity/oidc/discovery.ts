import type { OidcConfig } from "./config";
import { isRecord, readJsonLimited } from "./limited-json";

export const DISCOVERY_TTL_MS = 5 * 60_000;

export interface ProviderEndpoints {
  /** Issuer value from the discovery document (the `iss` claim). */
  issuer: string;
  /** Browser-facing authorization endpoint. */
  authorizationEndpoint: string;
  /** Server-facing token endpoint (issuerInternal host in Compose). */
  tokenEndpoint: string;
  /** Server-facing JWKS URI. */
  jwksUri: string;
  /** Browser-facing end-session endpoint, when the document publishes one. */
  endSessionEndpoint: string | null;
}

export interface DiscoveryIssuers {
  issuer: string;
  issuerInternal: string;
}

const cache = new Map<string, { at: number; value: ProviderEndpoints }>();

export function clearDiscoveryCache(): void {
  cache.clear();
}

/** Discovery document URL. Server fetches this on issuerInternal inside Compose. */
export function discoveryDocumentUrl(issuer: string): string {
  return `${issuer.replace(/\/$/, "")}/.well-known/openid-configuration`;
}

function parseHttpUrl(value: string): URL | null {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return null;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return null;
  if (url.username || url.password) return null;
  return url;
}

function issuerHost(issuer: string): string | null {
  return parseHttpUrl(issuer)?.host ?? null;
}

function hostAllowed(url: URL, issuers: DiscoveryIssuers): boolean {
  const hosts = new Set(
    [issuerHost(issuers.issuer), issuerHost(issuers.issuerInternal)].filter((host): host is string => Boolean(host)),
  );
  return hosts.has(url.host);
}

function withOrigin(endpoint: URL, issuer: string): string | null {
  const base = parseHttpUrl(issuer);
  if (!base) return null;
  const next = new URL(endpoint.toString());
  next.protocol = base.protocol;
  next.host = base.host;
  next.username = "";
  next.password = "";
  next.hash = "";
  return next.toString();
}

/**
 * Keeps the discovered path and pins the host to the server-reachable issuer.
 * Keycloak with KC_HOSTNAME advertises the public host; Compose must call issuerInternal.
 */
export function serverEndpoint(discovered: string, issuers: DiscoveryIssuers): string | null {
  const url = parseHttpUrl(discovered);
  if (!url || !hostAllowed(url, issuers)) return null;
  const internal = issuers.issuerInternal || issuers.issuer;
  return withOrigin(url, internal);
}

/** Keeps the discovered path and pins the host to the browser-facing issuer. */
export function browserEndpoint(discovered: string, issuers: DiscoveryIssuers): string | null {
  const url = parseHttpUrl(discovered);
  if (!url || !hostAllowed(url, issuers)) return null;
  return withOrigin(url, issuers.issuer || issuers.issuerInternal);
}

function configuredIssuer(value: string): string {
  return value.replace(/\/$/, "");
}

export function parseDiscoveryDocument(json: unknown, issuers: DiscoveryIssuers): ProviderEndpoints | null {
  if (!isRecord(json)) return null;
  const documentIssuer = typeof json.issuer === "string" ? configuredIssuer(json.issuer) : "";
  const allowed = new Set(
    [configuredIssuer(issuers.issuer), configuredIssuer(issuers.issuerInternal)].filter((item) => item.length > 0),
  );
  if (!documentIssuer || !allowed.has(documentIssuer)) return null;

  const authorization = typeof json.authorization_endpoint === "string" ? json.authorization_endpoint : "";
  const token = typeof json.token_endpoint === "string" ? json.token_endpoint : "";
  const jwks = typeof json.jwks_uri === "string" ? json.jwks_uri : "";
  const authorizationEndpoint = browserEndpoint(authorization, issuers);
  const tokenEndpoint = serverEndpoint(token, issuers);
  const jwksUri = serverEndpoint(jwks, issuers);
  if (!authorizationEndpoint || !tokenEndpoint || !jwksUri) return null;

  let endSessionEndpoint: string | null = null;
  if (typeof json.end_session_endpoint === "string" && json.end_session_endpoint.length > 0) {
    endSessionEndpoint = browserEndpoint(json.end_session_endpoint, issuers);
    if (!endSessionEndpoint) return null;
  }

  return { issuer: documentIssuer, authorizationEndpoint, tokenEndpoint, jwksUri, endSessionEndpoint };
}

export async function loadDiscovery(cfg: Pick<OidcConfig, "issuer" | "issuerInternal">): Promise<ProviderEndpoints | null> {
  const fetchIssuer = cfg.issuerInternal || cfg.issuer;
  if (!fetchIssuer) return null;
  const hit = cache.get(fetchIssuer);
  if (hit && Date.now() - hit.at < DISCOVERY_TTL_MS) return hit.value;
  try {
    const res = await fetch(discoveryDocumentUrl(fetchIssuer), {
      headers: { accept: "application/json" },
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(4_000),
    });
    if (!res.ok) return null;
    const parsed = parseDiscoveryDocument(await readJsonLimited(res), cfg);
    if (!parsed) return null;
    cache.set(fetchIssuer, { at: Date.now(), value: parsed });
    return parsed;
  } catch {
    return null;
  }
}
