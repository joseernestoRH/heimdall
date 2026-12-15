/** Read a Next.js dynamic route param, undoing any leftover percent-encoding. */
export function pathParam(raw: string | string[] | undefined): string {
  if (typeof raw !== "string" || raw === "") return "";
  let cur = raw;
  for (let i = 0; i < 3; i++) {
    try {
      const next = decodeURIComponent(cur);
      if (next === cur) break;
      cur = next;
    } catch {
      break;
    }
  }
  return cur;
}
