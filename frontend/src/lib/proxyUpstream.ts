/** Upstream validation for the Next.js → API proxy. */

function parseHttpUrl(raw: string): URL {
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    throw new Error("invalid upstream URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    throw new Error("upstream scheme must be http or https");
  }
  if (url.username || url.password) {
    throw new Error("upstream URL must not include credentials");
  }
  return url;
}

/** Operator-configured API upstream for OIDC. Allows Compose DNS, blocks metadata hosts. */
export function validateOidcUpstream(raw: string): URL {
  const url = parseHttpUrl(raw);
  const host = url.hostname.toLowerCase().replace(/\.$/, "");
  if (!host) throw new Error("upstream host is required");
  if (
    host === "169.254.169.254" ||
    host === "metadata.google.internal" ||
    host.startsWith("169.254.") ||
    host.startsWith("fe80:")
  ) {
    throw new Error("upstream host is not allowed");
  }
  return url;
}

/**
 * Dev/default: loopback only.
 * OIDC / Compose: the upstream comes from operator env (HEIMDALL_API_PROXY),
 * never from the browser — allow http(s) so ECS service discovery and Compose
 * DNS names work. Do not treat this as a user-controlled allowlist.
 */
export function validateDevUpstream(raw: string): URL {
  const url = parseHttpUrl(raw);
  const host = url.hostname.toLowerCase();
  const loopback = host === "127.0.0.1" || host === "localhost" || host === "[::1]" || host === "::1";
  if (loopback) return url;

  const oidcOrCompose =
    process.env.HEIMDALL_AUTH_MODE === "oidc" || process.env.HEIMDALL_ALLOW_COMPOSE_UPSTREAM === "true";
  if (oidcOrCompose) return validateOidcUpstream(raw);
  throw new Error("upstream host must be loopback (127.0.0.1, localhost, ::1)");
}
