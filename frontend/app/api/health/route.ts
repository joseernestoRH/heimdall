import { NextResponse } from "next/server";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

/** Liveness/readiness for Compose, ECS and Kubernetes — no auth, no identity. */
export async function GET() {
  return NextResponse.json({ status: "ok" }, { status: 200 });
}
