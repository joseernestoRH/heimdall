import { cookies } from "next/headers";
import { type NextRequest, NextResponse } from "next/server";
import { DEFAULT_DEV_OWNER, DEV_OWNER_COOKIE } from "@/identity/dev-cookie";
import { ownerIdSchema } from "@/identity/identity-schema";
import { validateDevUpstream } from "@/lib/proxyUpstream";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const OWNER_HEADER = "X-Heimdall-Owner-Id";
/** Client-supplied expected identity (React state). Not authorization — the
 *  proxy compares it to the httpOnly cookie and rejects mismatches. */
export const EXPECTED_OWNER_HEADER = "X-Heimdall-Expected-Owner";
/** Match Go monitor body limit; refuse to buffer larger requests. */
const MAX_BODY_BYTES = 64 * 1024;
const PROXY_TIMEOUT_MS = 20_000;

function defaultUpstream(): string {
  return process.env.HEIMDALL_API_PROXY ?? "http://127.0.0.1:8080";
}

async function readBoundedBody(req: NextRequest): Promise<ArrayBuffer | null> {
  if (req.method === "GET" || req.method === "HEAD") return null;
  const declared = req.headers.get("content-length");
  if (declared !== null) {
    const n = Number(declared);
    if (!Number.isFinite(n) || n < 0 || n > MAX_BODY_BYTES) {
      throw Object.assign(new Error("request body too large"), { status: 413 });
    }
  }
  const reader = req.body?.getReader();
  if (!reader) return new ArrayBuffer(0);
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    if (!value) continue;
    total += value.byteLength;
    if (total > MAX_BODY_BYTES) {
      try {
        await reader.cancel();
      } catch {
        /* ignore */
      }
      throw Object.assign(new Error("request body too large"), { status: 413 });
    }
    chunks.push(value);
  }
  const out = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.byteLength;
  }
  return out.buffer;
}

async function proxy(req: NextRequest, path: string[]): Promise<Response> {
  // Production auth is T010. Refuse to forward any API traffic from this
  // console until then — even if someone bypasses the blocked UI.
  if (process.env.NODE_ENV === "production") {
    return NextResponse.json(
      { error: { code: "unauthorized", message: "Production authentication is not configured yet." } },
      { status: 401 },
    );
  }

  let upstreamBase: URL;
  try {
    upstreamBase = validateDevUpstream(defaultUpstream());
  } catch (err) {
    return NextResponse.json(
      { error: { code: "misconfigured", message: err instanceof Error ? err.message : "invalid upstream" } },
      { status: 500 },
    );
  }

  const jar = await cookies();
  const raw = jar.get(DEV_OWNER_COOKIE)?.value;
  const parsed = ownerIdSchema.safeParse(raw);
  const ownerId = parsed.success ? parsed.data : DEFAULT_DEV_OWNER;

  const expectedRaw = req.headers.get(EXPECTED_OWNER_HEADER);
  if (expectedRaw !== null && expectedRaw !== "") {
    const expected = ownerIdSchema.safeParse(expectedRaw);
    if (!expected.success || expected.data !== ownerId) {
      return NextResponse.json(
        {
          error: {
            code: "identity_mismatch",
            message: "Request identity does not match the development cookie. Refresh and try again.",
          },
        },
        { status: 409 },
      );
    }
  }

  const target = new URL(`/api/v1/${path.map(encodeURIComponent).join("/")}`, upstreamBase);
  target.search = req.nextUrl.search;

  const headers = new Headers();
  const contentType = req.headers.get("content-type");
  if (contentType) headers.set("content-type", contentType);
  const ifMatch = req.headers.get("if-match");
  if (ifMatch) headers.set("if-match", ifMatch);
  const accept = req.headers.get("accept");
  if (accept) headers.set("accept", accept);
  // Server-injected identity; ignore any client-supplied owner header.
  headers.set(OWNER_HEADER, ownerId);

  let body: ArrayBuffer | null;
  try {
    body = await readBoundedBody(req);
  } catch (err) {
    const status = typeof err === "object" && err && "status" in err ? Number((err as { status: number }).status) : 400;
    return NextResponse.json(
      { error: { code: "payload_too_large", message: "Request body exceeds the allowed size." } },
      { status: status === 413 ? 413 : 400 },
    );
  }

  const timeout = AbortSignal.timeout(PROXY_TIMEOUT_MS);
  const signal = req.signal ? AbortSignal.any([req.signal, timeout]) : timeout;

  const init: RequestInit = {
    method: req.method,
    headers,
    cache: "no-store",
    redirect: "error",
    signal,
  };
  if (body !== null) {
    init.body = body;
    // Node fetch requires duplex when streaming; ArrayBuffer is fine without it,
    // but keep half for compatibility with undici.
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
