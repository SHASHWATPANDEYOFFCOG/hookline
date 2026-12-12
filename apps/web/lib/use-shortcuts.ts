"use client";
import * as React from "react";

export interface Shortcut {
  keys: string; // "/" | "?" | "g a" | "mod+k"
  description: string;
  run: () => void;
}

function isTyping(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null;
  return !!t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName));
}

/** matchSequence is exported for unit tests: does the key history end with `keys`? */
export function matchSequence(history: string[], keys: string): boolean {
  const seq = keys.split(" ");
  if (history.length < seq.length) return false;
  return seq.every((k, i) => history[history.length - seq.length + i] === k);
}

/** useShortcuts handles single keys, "g x" sequences (1 s window) and mod+k. */
export function useShortcuts(shortcuts: Shortcut[]) {
  const ref = React.useRef(shortcuts);
  React.useLayoutEffect(() => {
    ref.current = shortcuts;
  });
  React.useEffect(() => {
    let history: string[] = [];
    let timer: ReturnType<typeof setTimeout> | undefined;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        const s = ref.current.find((x) => x.keys === "mod+k");
        if (s) {
          e.preventDefault();
          s.run();
        }
        return;
      }
      if (isTyping(e) || e.metaKey || e.ctrlKey || e.altKey) return;
      history = [...history.slice(-3), e.key];
      clearTimeout(timer);
      timer = setTimeout(() => (history = []), 1000);
      // Longest sequences first so "g a" wins over a hypothetical "a".
      const sorted = [...ref.current].filter((s) => s.keys !== "mod+k").sort((a, b) => b.keys.length - a.keys.length);
      const hit = sorted.find((s) => matchSequence(history, s.keys));
      if (hit) {
        e.preventDefault();
        history = [];
        hit.run();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      clearTimeout(timer);
    };
  }, []);
}
