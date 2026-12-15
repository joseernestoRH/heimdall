import { cookies } from "next/headers";
import { type NextRequest, NextResponse } from "next/server";
import { DEFAULT_DEV_OWNER, DEV_OWNER_COOKIE } from "@/identity/dev-cookie";
import { authMode } from "@/identity/oidc/config";
import { openSession, SESSION_COOKIE } from "@/identity/oidc/session";
import { ownerIdSchema } from "@/identity/identity-schema";
import { MAX_PROXY_BODY_BYTES, ProxyBodyError, readBoundedBody } from "@/lib/proxyBody";
import { EXPECTED_OWNER_HEADER, requireExpectedOwner } from "@/lib/proxyIdentity";
import { validateDevUpstream } from "@/lib/proxyUpstream";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const OWNER_HEADER = "X-Heimdall-Owner-Id";
export { EXPECTED_OWNER_HEADER };
const PROXY_TIMEOUT_MS = 20_000;

function defaultUpstream(): string {
  return process.env.HEIMDALL_API_PROXY ?? "http://127.0.0.1:8080";
}

async function resolveIdentity(req: NextRequest): Promise<
  | { ok: true; ownerId: string; bearer?: string }
  | { ok: false; status: number; code: string; message: string }
> {
  const mode = authMode();
  if (mode === "oidc") {
    const secret = process.env.HEIMDALL_SESSION_SECRET ?? "";
    const jar = await cookies();
    const raw = jar.get(SESSION_COOKIE)?.value;
    if (!raw || !secret) {
      return { ok: false, status: 401, code: "unauthorized", message: "Sign in required." };
    }
    const session = openSession(raw, secret);
    if (!session) {
      return { ok: false, status: 401, code: "unauthorized", message: "Session expired." };
    }
    const identity = requireExpectedOwner(req.headers.get(EXPECTED_OWNER_HEADER), session.ownerId);
    if (!identity.ok) {
      return { ok: false, status: identity.status, code: identity.code, message: identity.message };
    }
    return { ok: true, ownerId: session.ownerId, bearer: session.accessToken };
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

async function proxy(req: NextRequest, path: string[]): Promise<Response> {
  // Deadline covers body read + upstream round-trip so slow uploads cannot hang.
  const timeout = AbortSignal.timeout(PROXY_TIMEOUT_MS);
  const signal = req.signal ? AbortSignal.any([req.signal, timeout]) : timeout;

  let upstreamBase: URL;
  try {
    upstreamBase = validateDevUpstream(defaultUpstream());
  } catch (err) {
    return NextResponse.json(
      { error: { code: "misconfigured", message: err instanceof Error ? err.message : "invalid upstream" } },
      { status: 500 },
    );
  }

  const resolved = await resolveIdentity(req);
  if (!resolved.ok) {
    return NextResponse.json(
      { error: { code: resolved.code, message: resolved.message } },
      { status: resolved.status },
    );
  }
  const { ownerId, bearer } = resolved;

  const target = new URL(`/api/v1/${path.map(encodeURIComponent).join("/")}`, upstreamBase);
  target.search = req.nextUrl.search;

  const headers = new Headers();
  const contentType = req.headers.get("content-type");
  if (contentType) headers.set("content-type", contentType);
  const ifMatch = req.headers.get("if-match");
  if (ifMatch) headers.set("if-match", ifMatch);
  const accept = req.headers.get("accept");
  if (accept) headers.set("accept", accept);
  // Server-injected identity; ignore any client-supplied owner/Authorization.
  headers.set(OWNER_HEADER, ownerId);
  if (bearer) headers.set("Authorization", `Bearer ${bearer}`);

  let body: ArrayBuffer | null = null;
  if (req.method !== "GET" && req.method !== "HEAD") {
    try {
      body = await readBoundedBody(req.body, MAX_PROXY_BODY_BYTES, signal, req.headers.get("content-length"));
    } catch (err) {
      if (err instanceof ProxyBodyError) {
        if (err.status === 499 || signal.aborted) {
          return new NextResponse(null, { status: 499 });
        }
        return NextResponse.json(
          {
            error: {
              code: err.status === 413 ? "payload_too_large" : "bad_request",
              message: err.message,
            },
          },
          { status: err.status === 413 ? 413 : 400 },
        );
      }
      if (signal.aborted) {
        return new NextResponse(null, { status: 499 });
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
      return new NextResponse(null, { status: 499 });
    }
    if (timeout.aborted) {
      return NextResponse.json(
        { error: { code: "timeout", message: "Heimdall API did not respond in time." } },
        { status: 504 },
      );
    }
    return NextResponse.json(
      { error: { code: "network", message: "Heimdall API is unreachable. Is the local backend running?" } },
      { status: 502 },
    );
  }

  const out = new NextResponse(upstream.body, { status: upstream.status, statusText: upstream.statusText });
  const ct = upstream.headers.get("content-type");
  if (ct) out.headers.set("content-type", ct);
  out.headers.set("cache-control", "no-store");
  return out;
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
