import { describe, expect, it } from "vitest";
import { discoveryDocumentUrl, parseDiscoveryDocument, type DiscoveryIssuers } from "./discovery";

const issuers: DiscoveryIssuers = {
  issuer: "http://localhost:8081/realms/heimdall",
  issuerInternal: "http://keycloak:8080/realms/heimdall",
};

const document = {
  issuer: "http://localhost:8081/realms/heimdall",
  authorization_endpoint: "http://localhost:8081/realms/heimdall/protocol/openid-connect/auth",
  token_endpoint: "http://localhost:8081/realms/heimdall/protocol/openid-connect/token",
  jwks_uri: "http://localhost:8081/realms/heimdall/protocol/openid-connect/certs",
  end_session_endpoint: "http://localhost:8081/realms/heimdall/protocol/openid-connect/logout",
};

describe("OIDC discovery", () => {
  it("builds the discovery URL from the issuer used for server-side fetches", () => {
    expect(discoveryDocumentUrl("http://keycloak:8080/realms/heimdall")).toBe(
      "http://keycloak:8080/realms/heimdall/.well-known/openid-configuration",
    );
    expect(discoveryDocumentUrl("http://keycloak:8080/realms/heimdall/")).toBe(
      "http://keycloak:8080/realms/heimdall/.well-known/openid-configuration",
    );
  });

  it("keeps discovered paths and uses the internal host for token and JWKS calls", () => {
    const parsed = parseDiscoveryDocument(document, issuers);
    expect(parsed?.tokenEndpoint).toBe("http://keycloak:8080/realms/heimdall/protocol/openid-connect/token");
    expect(parsed?.jwksUri).toBe("http://keycloak:8080/realms/heimdall/protocol/openid-connect/certs");
    expect(parsed?.authorizationEndpoint).toBe("http://localhost:8081/realms/heimdall/protocol/openid-connect/auth");
    expect(parsed?.endSessionEndpoint).toBe("http://localhost:8081/realms/heimdall/protocol/openid-connect/logout");
  });

  it("rejects a token endpoint on a foreign host", () => {
    expect(
      parseDiscoveryDocument(
        { ...document, token_endpoint: "https://evil.example/token" },
        issuers,
      ),
    ).toBeNull();
  });
});
