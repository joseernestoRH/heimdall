import { cookies } from "next/headers";
import { type NextRequest, NextResponse } from "next/server";
import { DEFAULT_DEV_OWNER, DEV_OWNER_COOKIE } from "@/identity/dev-cookie";
import { ownerIdSchema } from "@/identity/identity-schema";
import { authMode, oidcConfig } from "@/identity/oidc/config";
import { refreshSession } from "@/identity/oidc/refresh";
import {
  accessTokenExpiring,
  clearSessionCookie,
  isLegacyPlaintextSeal,
  openSession,
  readNamed,
  sealSession,
  SESSION_COOKIE,
  sessionCookieMaxAge,
  sessionIsActive,
  writeNamed,
} from "@/identity/oidc/session";
import { MAX_PROXY_BODY_BYTES, ProxyBodyError, readBoundedBody } from "@/lib/proxyBody";
import { EXPECTED_OWNER_HEADER, requireExpectedOwner, upstreamProxyHeaders } from "@/lib/proxyIdentity";
import { validateDevUpstream, validateOidcUpstream } from "@/lib/proxyUpstream";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

export { EXPECTED_OWNER_HEADER };
const PROXY_TIMEOUT_MS = 20_000;

function defaultUpstream(): string {
  return process.env.HEIMDALL_API_PROXY ?? "http://127.0.0.1:8080";
}

interface SessionSeal {
  value: string;
  maxAge: number;
}

type ResolvedIdentity =
  | { ok: true; ownerId: string; bearer?: string; seal?: SessionSeal }
  | { ok: false; status: number; code: string; message: string; clearSession?: boolean; seal?: SessionSeal };

async function resolveIdentity(req: NextRequest): Promise<ResolvedIdentity> {
  const mode = authMode();
  if (mode === "oidc") {
    const { secret } = oidcConfig();
    if (!secret || secret.length < 16) {
      return { ok: false, status: 500, code: "misconfigured", message: "OIDC session is not configured." };
    }
    const jar = await cookies();
    const raw = readNamed(jar, SESSION_COOKIE);
    const session = raw ? openSession(raw, secret) : null;
    if (!session || !sessionIsActive(session)) {
      return {
        ok: false,
        status: 401,
        code: "unauthorized",
        message: "Sign in required.",
        clearSession: Boolean(raw),
      };
    }

    let current = session;
    let seal: SessionSeal | undefined;
    if (accessTokenExpiring(current)) {
      const next = await refreshSession(current);
      if (next) {
        current = next;
        seal = { value: sealSession(next, secret), maxAge: sessionCookieMaxAge(next) };
      } else if (current.expiresAt <= Date.now()) {
        return {
          ok: false,
          status: 401,
          code: "unauthorized",
          message: "Session expired. Sign in again.",
          clearSession: true,
        };
      }
    }
    if (!seal && raw && isLegacyPlaintextSeal(raw)) {
      seal = { value: sealSession(current, secret), maxAge: sessionCookieMaxAge(current) };
    }

    const identity = requireExpectedOwner(req.headers.get(EXPECTED_OWNER_HEADER), current.ownerId);
    if (!identity.ok) {
      return { ok: false, status: identity.status, code: identity.code, message: identity.message, seal };
    }
    return { ok: true, ownerId: current.ownerId, bearer: current.accessToken, seal };
  }

  if (process.env.NODE_ENV === "production") {
    return {
      ok: false,
      status: 401,
      code: "unauthorized",
      message: "Production authentication is not configured yet.",
    };
  }

  const jar = await cookies();
  const raw = jar.get(DEV_OWNER_COOKIE)?.value;
  const parsed = ownerIdSchema.safeParse(raw);
  const ownerId = parsed.success ? parsed.data : DEFAULT_DEV_OWNER;
  const identity = requireExpectedOwner(req.headers.get(EXPECTED_OWNER_HEADER), ownerId);
  if (!identity.ok) {
    return { ok: false, status: identity.status, code: identity.code, message: identity.message };
  }
  return { ok: true, ownerId };
}

function stamp(res: NextResponse, resolved: ResolvedIdentity): NextResponse {
  if (resolved.seal) writeNamed(res.cookies, SESSION_COOKIE, resolved.seal.value, resolved.seal.maxAge);
  if (!resolved.ok && resolved.clearSession) clearSessionCookie(res.cookies);
  return res;
}

async function proxy(req: NextRequest, path: string[]): Promise<Response> {
  // Deadline covers body read + upstream round-trip so slow uploads cannot hang.
  const timeout = AbortSignal.timeout(PROXY_TIMEOUT_MS);
  const signal = req.signal ? AbortSignal.any([req.signal, timeout]) : timeout;

  let upstreamBase: URL;
  try {
    const raw = defaultUpstream();
    upstreamBase = authMode() === "oidc" ? validateOidcUpstream(raw) : validateDevUpstream(raw);
  } catch (err) {
    return NextResponse.json(
      { error: { code: "misconfigured", message: err instanceof Error ? err.message : "invalid upstream" } },
      { status: 500 },
    );
  }

  const resolved = await resolveIdentity(req);
  if (!resolved.ok) {
    return stamp(
      NextResponse.json({ error: { code: resolved.code, message: resolved.message } }, { status: resolved.status }),
      resolved,
    );
  }

  const target = new URL(`/api/v1/${path.map(encodeURIComponent).join("/")}`, upstreamBase);
  target.search = req.nextUrl.search;
  const headers = upstreamProxyHeaders(req.headers, resolved.ownerId, resolved.bearer);

  let body: ArrayBuffer | null = null;
  if (req.method !== "GET" && req.method !== "HEAD") {
    try {
      body = await readBoundedBody(req.body, MAX_PROXY_BODY_BYTES, signal, req.headers.get("content-length"));
    } catch (err) {
      if (err instanceof ProxyBodyError) {
        if (err.status === 499 || signal.aborted) {
          return stamp(new NextResponse(null, { status: 499 }), resolved);
        }
        return stamp(
          NextResponse.json(
            {
              error: {
                code: err.status === 413 ? "payload_too_large" : "bad_request",
                message: err.message,
              },
            },
            { status: err.status === 413 ? 413 : 400 },
          ),
          resolved,
        );
      }
      if (signal.aborted) {
        return stamp(new NextResponse(null, { status: 499 }), resolved);
      }
      throw err;
    }
  }

  const init: RequestInit = {
    method: req.method,
    headers,
    cache: "no-store",
    redirect: "error",
    signal,
  };
  if (body !== null) {
    init.body = body;
    (init as RequestInit & { duplex?: string }).duplex = "half";
  }

  let upstream: Response;
  try {
    upstream = await fetch(target, init);
  } catch {
    if (req.signal?.aborted) {
      return stamp(new NextResponse(null, { status: 499 }), resolved);
    }
    if (timeout.aborted) {
      return stamp(
        NextResponse.json(
          { error: { code: "timeout", message: "Heimdall API did not respond in time." } },
          { status: 504 },
        ),
        resolved,
      );
    }
    return stamp(
      NextResponse.json(
        { error: { code: "network", message: "Heimdall API is unreachable. Is the local backend running?" } },
        { status: 502 },
      ),
      resolved,
    );
  }

  const out = new NextResponse(upstream.body, { status: upstream.status, statusText: upstream.statusText });
  const ct = upstream.headers.get("content-type");
  if (ct) out.headers.set("content-type", ct);
  out.headers.set("cache-control", "no-store");
  return stamp(out, resolved);
}

type Ctx = { params: Promise<{ path: string[] }> };

export async function GET(req: NextRequest, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(req, path);
}
export async function POST(req: NextRequest, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(req, path);
}
export async function PATCH(req: NextRequest, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(req, path);
}
export async function PUT(req: NextRequest, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(req, path);
}
export async function DELETE(req: NextRequest, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(req, path);
}
