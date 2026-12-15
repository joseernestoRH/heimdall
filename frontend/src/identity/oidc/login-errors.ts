const LOGIN_ERROR_MESSAGES = {
  missing_code: "The identity provider did not return an authorization code.",
  missing_pkce: "Sign-in expired in this browser. Start again.",
  bad_pkce: "Sign-in could not be verified. Start again.",
  state_mismatch: "Sign-in did not match this browser. Start again.",
  token_exchange: "The identity provider rejected the sign-in request.",
  id_token: "The identity provider returned an ID token this server could not accept.",
  nonce_mismatch: "Sign-in did not match this browser. Start again.",
  no_sub: "The identity provider did not return a subject.",
  no_membership: "This account has no Heimdall owner membership.",
  provider: "The identity provider rejected sign-in.",
  config: "Sign-in is not configured on this server.",
} as const;

export type LoginErrorCode = keyof typeof LOGIN_ERROR_MESSAGES;

export function loginErrorDetail(code: string | undefined): string | undefined {
  if (!code) return undefined;
  if (Object.hasOwn(LOGIN_ERROR_MESSAGES, code)) {
    return LOGIN_ERROR_MESSAGES[code as LoginErrorCode];
  }
  return "Sign-in could not be completed. Try again.";
}
