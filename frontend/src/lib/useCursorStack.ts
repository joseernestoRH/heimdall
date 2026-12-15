"use client";

import { useCallback, useState } from "react";
import { isRepeatedCursor, pushCursor, resetCursorStack } from "./cursorStack";

/**
 * Cursor stack keyed by scope (window/owner/filter). When the scope changes,
 * the stack resets without an effect — React keeps the previous state object
 * until the next setter, and we read through the scope key.
 */
export function useCursorStack(scopeKey: string) {
  const [state, setState] = useState(() => ({ key: scopeKey, cursors: resetCursorStack() }));
  const cursors = state.key === scopeKey ? state.cursors : resetCursorStack();
  const cursor = cursors.at(-1) ?? "";

  const goPrev = useCallback(() => {
    setState((prev) => {
      const stack = prev.key === scopeKey ? prev.cursors : resetCursorStack();
      if (stack.length <= 1) return { key: scopeKey, cursors: stack };
      return { key: scopeKey, cursors: stack.slice(0, -1) };
    });
  }, [scopeKey]);

  const goNext = useCallback(
    (next: string) => {
      setState((prev) => {
        const stack = prev.key === scopeKey ? prev.cursors : resetCursorStack();
        if (isRepeatedCursor(stack, next)) return { key: scopeKey, cursors: stack };
        return { key: scopeKey, cursors: pushCursor(stack, next) };
      });
    },
    [scopeKey],
  );

  return { cursors, cursor, goPrev, goNext, canGoNext: (next: string) => Boolean(next) && !isRepeatedCursor(cursors, next) };
}
