/**
 * Development-only gate. Next.js (and Vitest) replace `process.env.NODE_ENV`
 * at build time, so the production client bundle drops every branch that
 * depends on this being true — including the owner header and identity switcher.
 */
export function isDevRuntime(): boolean {
  return process.env.NODE_ENV !== "production";
}
