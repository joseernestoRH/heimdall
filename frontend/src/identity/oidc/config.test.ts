import { describe, expect, it } from "vitest";
import { authMode, oidcConfig, oidcReady, publicOrigin } from "./config";
import { acceptedEndSession } from "./end-session";

const base = {
  HEIMDALL_OIDC_ISSUER: "http://localhost:8081/realms/heimdall",
  HEIMDALL_OIDC_ISSUER_INTERNAL: "http://keycloak:8080/realms/heimdall",
  HEIMDALL_OIDC_CLIENT_ID: "heimdall-console",
  HEIMDALL_OIDC_REDIRECT_URI: "http://localhost:3000/api/auth/callback",
  HEIMDALL_SESSION_SECRET: "demo-lab-session-secret-not-for-production",
};

describe("auth mode", () => {
  it("keeps the development stub when auth mode is unset outside production", () => {
    expect(authMode({ NODE_ENV: "development" })).toBe("dev");
    expect(authMode({ NODE_ENV: "development", HEIMDALL_AUTH_MODE: "dev" })).toBe("dev");
  });

  it("blocks a production runtime unless OIDC is selected", () => {
    expect(authMode({ NODE_ENV: "production" })).toBe("none");
    expect(authMode({ NODE_ENV: "production", HEIMDALL_AUTH_MODE: "dev" })).toBe("none");
    expect(authMode({ NODE_ENV: "production", HEIMDALL_AUTH_MODE: "oidc" })).toBe("oidc");
  });

  it("requires a long session secret and http issuers before OIDC is ready", () => {
    expect(oidcReady({ ...base, NODE_ENV: "production", HEIMDALL_AUTH_MODE: "oidc", HEIMDALL_SESSION_SECRET: "short" })).toBe(
      false,
    );
    expect(oidcReady({ ...base, NODE_ENV: "production", HEIMDALL_AUTH_MODE: "oidc" })).toBe(true);
  });

  it("requires a client secret for confidential client auth and when a secret is set", () => {
    const oidc = { ...base, NODE_ENV: "production" as const, HEIMDALL_AUTH_MODE: "oidc" };
    expect(oidcReady({ ...oidc, HEIMDALL_OIDC_CLIENT_AUTH: "client_secret_post" })).toBe(false);
    expect(oidcReady({ ...oidc, HEIMDALL_OIDC_CLIENT_SECRET: "short" })).toBe(false);
    expect(
      oidcReady({
        ...oidc,
        HEIMDALL_OIDC_CLIENT_AUTH: "client_secret_post",
        HEIMDALL_OIDC_CLIENT_SECRET: "demo-console-client-secret-local-only",
      }),
    ).toBe(true);
  });
});

describe("publicOrigin", () => {
  it("derives the browser origin from the redirect URI", () => {
    expect(publicOrigin(oidcConfig(base))).toBe("http://localhost:3000");
  });
});

describe("acceptedEndSession", () => {
  it("accepts the public issuer host and rejects a foreign host", () => {
    const issuers = ["http://localhost:8081/realms/heimdall", "http://keycloak:8080/realms/heimdall"];
    expect(acceptedEndSession("http://localhost:8081/realms/heimdall/protocol/openid-connect/logout", issuers)).toContain(
      "localhost:8081",
    );
    expect(acceptedEndSession("https://evil.example/logout", issuers)).toBeNull();
  });
});
