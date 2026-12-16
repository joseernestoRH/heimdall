import { cookies } from "next/headers";
import { oidcConfig } from "./config";
import { openSession, readNamed, SESSION_COOKIE, type SessionPayload } from "./seal";

export async function readSession(): Promise<SessionPayload | null> {
  const { secret } = oidcConfig();
  if (!secret) return null;
  const jar = await cookies();
  const raw = readNamed(jar, SESSION_COOKIE);
  if (!raw) return null;
  return openSession(raw, secret);
}

export {
  PKCE_COOKIE,
  SESSION_COOKIE,
  SESSION_TTL_SECONDS,
  accessTokenExpiring,
  claimString,
  clearPkceCookie,
  clearSessionCookie,
  codeChallengeS256,
  isLegacyPlaintextSeal,
  cookieOpts,
  decodeJwtPayload,
  newPkce,
  openPkce,
  openSession,
  ownersForSubject,
  parseOwnerList,
  publicSession,
  readNamed,
  safeEqual,
  sealPkce,
  sealSession,
  sessionCookieMaxAge,
  sessionIsActive,
  writeNamed,
} from "./seal";
export type { CookieReader, CookieWriter, PkcePayload, SessionPayload } from "./seal";
