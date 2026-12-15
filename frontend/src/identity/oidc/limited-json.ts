export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Reads a JSON body only when it stays under max bytes. */
export async function readJsonLimited(res: Response, max = 65_536): Promise<unknown> {
  const declared = Number(res.headers.get("content-length") ?? "");
  if (Number.isFinite(declared) && declared > max) throw new Error("response too large");
  const buf = await res.arrayBuffer();
  if (buf.byteLength > max) throw new Error("response too large");
  return JSON.parse(new TextDecoder().decode(buf)) as unknown;
}
