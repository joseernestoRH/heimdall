import { createSign, generateKeyPairSync, type KeyObject } from "node:crypto";
import { describe, expect, it } from "vitest";
import { validateIdTokenClaims, verifyRs256Jwt } from "./id-token";

const ISSUER = "http://localhost:8081/realms/heimdall";
const AUDIENCE = "heimdall-console";
const NONCE = "nonce-stored-in-the-pkce-cookie";

function claims(nonce: string, nowSec: number): Record<string, unknown> {
  return {
    iss: ISSUER,
    aud: AUDIENCE,
    exp: nowSec + 300,
    sub: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
    nonce,
  };
}

describe("ID token claims", () => {
  it("rejects a nonce that does not match the value stored at login", () => {
    const nowSec = 1_700_000_000;
    const reason = validateIdTokenClaims(claims("other-nonce-value-here", nowSec), {
      issuers: [ISSUER],
      audience: AUDIENCE,
      nonce: NONCE,
      nowSec,
    });
    expect(reason).toBe("nonce_mismatch");
    expect(
      validateIdTokenClaims(claims(NONCE, nowSec), {
        issuers: [ISSUER],
        audience: AUDIENCE,
        nonce: NONCE,
        nowSec,
      }),
    ).toBeNull();
  });
});

describe("ID token signature", () => {
  it("accepts RS256 from a JWKS key and still fails a nonce mismatch", () => {
    const { publicKey, privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
    const jwk = publicKey.export({ format: "jwk" });
    if (typeof jwk.n !== "string" || typeof jwk.e !== "string") throw new Error("missing RSA jwk");
    const key = { kty: "RSA", n: jwk.n, e: jwk.e, kid: "key-1" };
    const nowSec = 1_700_000_000;
    const token = signRs256(privateKey, "key-1", claims(NONCE, nowSec));
    const verified = verifyRs256Jwt(token, [key]);
    expect(verified?.sub).toBe("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa");
    expect(
      validateIdTokenClaims(verified ?? {}, {
        issuers: [ISSUER],
        audience: AUDIENCE,
        nonce: "different-nonce-value",
        nowSec,
      }),
    ).toBe("nonce_mismatch");
    const [h, p, sig] = token.split(".");
    const flipped = `${sig?.startsWith("A") ? "B" : "A"}${sig?.slice(1) ?? ""}`;
    expect(verifyRs256Jwt(`${h}.${p}.${flipped}`, [key])).toBeNull();
    const noneHeader = Buffer.from(JSON.stringify({ alg: "none", typ: "JWT" })).toString("base64url");
    expect(verifyRs256Jwt(`${noneHeader}.${p}.`, [key])).toBeNull();
  });
});

function signRs256(privateKey: KeyObject, kid: string, payload: Record<string, unknown>): string {
  const header = Buffer.from(JSON.stringify({ alg: "RS256", typ: "JWT", kid })).toString("base64url");
  const body = Buffer.from(JSON.stringify(payload)).toString("base64url");
  const input = `${header}.${body}`;
  const signer = createSign("RSA-SHA256");
  signer.update(input);
  signer.end();
  return `${input}.${signer.sign(privateKey).toString("base64url")}`;
}
