/** Upstream validation for the Next.js → API proxy. */

/**
 * Dev/default: loopback only.
 * OIDC / Compose: the upstream comes from operator env (HEIMDALL_API_PROXY),
 * never from the browser — allow http(s) so ECS service discovery and Compose
 * DNS names work. Do not treat this as a user-controlled allowlist.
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

  const oidcOrCompose =
    process.env.HEIMDALL_AUTH_MODE === "oidc" ||
    process.env.HEIMDALL_ALLOW_COMPOSE_UPSTREAM === "true";
  if (oidcOrCompose) {
    return url;
  }
  throw new Error("upstream host must be loopback (127.0.0.1, localhost, ::1)");
}
