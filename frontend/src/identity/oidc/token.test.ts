import { afterEach, describe, expect, it, vi } from "vitest";
import type { OidcConfig } from "./config";
import { clearDiscoveryCache, discoveryDocumentUrl } from "./discovery";
import { refreshSession } from "./refresh";
import { fetchToken } from "./token";

const SECRET = "demo-console-client-secret-local-only";
const INTERNAL = "http://keycloak:8080/realms/heimdall";

const confidential: OidcConfig = {
  issuer: "http://localhost:8081/realms/heimdall",
  issuerInternal: INTERNAL,
  clientId: "heimdall-console",
  clientSecret: SECRET,
  clientAuth: "client_secret_post",
  redirectUri: "http://localhost:3000/api/auth/callback",
  postLogout: "http://localhost:3000/",
  secret: "demo-lab-session-secret-not-for-production",
};

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  clearDiscoveryCache();
});

describe("confidential client token request", () => {
  it("includes client_secret in the token body and calls the internal token endpoint", async () => {
    const calls: { url: string; body: string }[] = [];
    vi.stubGlobal("fetch", async (input: string | URL, init?: RequestInit) => {
      const url = String(input);
      const body = init?.body instanceof URLSearchParams ? init.body.toString() : "";
      calls.push({ url, body });
      if (url.endsWith("/.well-known/openid-configuration")) {
        return jsonResponse({
          issuer: confidential.issuer,
          authorization_endpoint: `${confidential.issuer}/protocol/openid-connect/auth`,
          token_endpoint: `${confidential.issuer}/protocol/openid-connect/token`,
          jwks_uri: `${confidential.issuer}/protocol/openid-connect/certs`,
          end_session_endpoint: `${confidential.issuer}/protocol/openid-connect/logout`,
        });
      }
      return jsonResponse({
        access_token: "opaque-access-token-value",
        expires_in: 300,
        refresh_token: "rotated-refresh-token",
      });
    });

    vi.stubEnv("HEIMDALL_OIDC_ISSUER", confidential.issuer);
    vi.stubEnv("HEIMDALL_OIDC_ISSUER_INTERNAL", confidential.issuerInternal);
    vi.stubEnv("HEIMDALL_OIDC_CLIENT_ID", confidential.clientId);
    vi.stubEnv("HEIMDALL_OIDC_CLIENT_SECRET", SECRET);
    vi.stubEnv("HEIMDALL_OIDC_CLIENT_AUTH", "client_secret_post");
    vi.stubEnv("HEIMDALL_SESSION_SECRET", confidential.secret);

    const issuedAt = Date.now();
    const next = await refreshSession({
      accessToken: "old-access-token-value",
      refreshToken: "old-refresh-token",
      expiresAt: issuedAt + 1_000,
      issuedAt,
      subject: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
      ownerId: "owner-a",
      owners: ["owner-a"],
    });

    expect(calls[0]?.url).toBe(discoveryDocumentUrl(INTERNAL));
    expect(calls[1]?.url).toBe(`${INTERNAL}/protocol/openid-connect/token`);
    expect(calls[1]?.body).toContain("grant_type=refresh_token");
    expect(calls[1]?.body).toContain(`client_secret=${SECRET}`);
    expect(next?.accessToken).toBe("opaque-access-token-value");
    expect(next?.issuedAt).toBe(issuedAt);

    clearDiscoveryCache();
    const publicBody = await fetchToken({ ...confidential, clientSecret: "", clientAuth: "none" }, { grant_type: "refresh_token", refresh_token: "old-refresh-token" });
    const publicCall = calls.at(-1);
    expect(publicBody?.access_token).toBe("opaque-access-token-value");
    expect(publicCall?.body).not.toContain("client_secret");
  });
});
