/**
 * Cursor pagination helpers: reset when scope changes, refuse to append a
 * repeated next cursor (API stuck / bug), and never treat empty as progress.
 */

export function pushCursor(stack: readonly string[], next: string): string[] {
  if (!next) return [...stack];
  if (stack.includes(next)) return [...stack];
  return [...stack, next];
}

export function resetCursorStack(): string[] {
  return [""];
}

/** True when advancing would re-use a cursor already on the stack. */
export function isRepeatedCursor(stack: readonly string[], next: string): boolean {
  return Boolean(next) && stack.includes(next);
}
