/** Upstream validation for the Next.js → API proxy. */

const COMPOSE_HOSTS = new Set(["heimdall-api", "heimdall-api-demo", "heimdall-web"]);

/**
 * Dev/default: loopback only.
 * Compose demo/OIDC: allow fixed service DNS names when HEIMDALL_AUTH_MODE=oidc
 * or HEIMDALL_ALLOW_COMPOSE_UPSTREAM=true (never arbitrary customer hosts).
 */
export function validateDevUpstream(raw: string): URL {
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    throw new Error("invalid upstream URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    throw new Error("upstream scheme must be http or https");
  }
  const host = url.hostname.toLowerCase();
  const loopback =
    host === "127.0.0.1" || host === "localhost" || host === "[::1]" || host === "::1";
  if (loopback) return url;

  const composeOk =
    process.env.HEIMDALL_AUTH_MODE === "oidc" ||
    process.env.HEIMDALL_ALLOW_COMPOSE_UPSTREAM === "true";
  if (composeOk && COMPOSE_HOSTS.has(host)) {
    return url;
  }
  throw new Error("upstream host must be loopback (127.0.0.1, localhost, ::1)");
}
