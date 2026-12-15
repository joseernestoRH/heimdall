/** Development upstream must be loopback HTTP(S). Reject anything else. */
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
  if (!loopback) {
    throw new Error("upstream host must be loopback (127.0.0.1, localhost, ::1)");
  }
  return url;
}
