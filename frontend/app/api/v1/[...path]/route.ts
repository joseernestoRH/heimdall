import { cookies } from "next/headers";
import { type NextRequest, NextResponse } from "next/server";
import { DEFAULT_DEV_OWNER, DEV_OWNER_COOKIE } from "@/identity/dev-cookie";
import { ownerIdSchema } from "@/identity/identity-schema";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const UPSTREAM = process.env.HEIMDALL_API_PROXY ?? "http://127.0.0.1:8080";
const OWNER_HEADER = "X-Heimdall-Owner-Id";

async function proxy(req: NextRequest, path: string[]): Promise<Response> {
  // Production auth is T010. Refuse to forward any API traffic from this
  // console until then — even if someone bypasses the blocked UI.
  if (process.env.NODE_ENV === "production") {
    return NextResponse.json(
      { error: { code: "unauthorized", message: "Production authentication is not configured yet." } },
      { status: 401 },
    );
  }

  const jar = await cookies();
  const raw = jar.get(DEV_OWNER_COOKIE)?.value;
  const parsed = ownerIdSchema.safeParse(raw);
  const ownerId = parsed.success ? parsed.data : DEFAULT_DEV_OWNER;

  const target = new URL(`/api/v1/${path.map(encodeURIComponent).join("/")}`, UPSTREAM);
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

  const init: RequestInit = {
    method: req.method,
    headers,
    cache: "no-store",
    duplex: "half",
  } as RequestInit;

  if (req.method !== "GET" && req.method !== "HEAD") {
    init.body = await req.arrayBuffer();
  }

  let upstream: Response;
  try {
    upstream = await fetch(target, init);
  } catch {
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
