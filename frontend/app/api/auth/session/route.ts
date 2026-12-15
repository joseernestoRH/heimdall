import { NextResponse } from "next/server";
import { authMode } from "@/identity/oidc/config";
import { publicSession, readSession, sessionIsActive } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

export async function GET() {
  if (authMode() !== "oidc") {
    return NextResponse.json(publicSession(null), { headers: { "cache-control": "no-store" } });
  }
  const session = await readSession();
  const active = session && sessionIsActive(session) ? session : null;
  return NextResponse.json(publicSession(active), { headers: { "cache-control": "no-store" } });
}
