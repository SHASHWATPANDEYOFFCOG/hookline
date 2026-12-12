"use client";
import { ChevronRight } from "lucide-react";
import * as React from "react";
import { cn } from "@/lib/cn";
import { CopyButton } from "./states";

// JsonViewer renders payloads as text nodes only (never HTML), collapsible per object/array.

function Node({ name, value, depth }: { name?: string; value: unknown; depth: number }) {
  const [open, setOpen] = React.useState(depth < 2);
  const isObj = value !== null && typeof value === "object";
  const keyLabel = name !== undefined ? <span className="text-accent-text">&quot;{name}&quot;</span> : null;
  if (!isObj) {
    let cls = "text-fg";
    let text: string;
    if (typeof value === "string") {
      cls = "text-success";
      text = JSON.stringify(value);
    } else if (typeof value === "number") {
      cls = "text-retrying";
      text = String(value);
    } else if (typeof value === "boolean") {
      cls = "text-paused";
      text = String(value);
    } else {
      cls = "text-fg-subtle";
      text = "null";
    }
    return (
      <div className="pl-4">
        {keyLabel}
        {keyLabel && ": "}
        <span className={cls}>{text}</span>
      </div>
    );
  }
  const entries = Array.isArray(value) ? value.map((v, i) => [String(i), v] as const) : Object.entries(value as Record<string, unknown>);
  const [o, c] = Array.isArray(value) ? ["[", "]"] : ["{", "}"];
  return (
    <div className={depth > 0 ? "pl-4" : ""}>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        className="-ml-4 inline-flex items-center rounded-sm text-fg-muted hover:text-fg"
      >
        <ChevronRight size={12} strokeWidth={2} className={cn("transition-state", open && "rotate-90")} aria-hidden />
        <span className="sr-only">{open ? "Collapse" : "Expand"} {name ?? "root"}</span>
      </button>
      {keyLabel}
      {keyLabel && ": "}
      <span className="text-fg-muted">{o}</span>
      {open ? (
        <>
          {entries.map(([k, v]) => (
            <Node key={k} name={Array.isArray(value) ? undefined : k} value={v} depth={depth + 1} />
          ))}
          <span className="text-fg-muted">{c}</span>
        </>
      ) : (
        <span className="text-fg-subtle"> {entries.length} {entries.length === 1 ? "item" : "items"} {c}</span>
      )}
    </div>
  );
}

export function JsonViewer({ value, className }: { value: unknown; className?: string }) {
  const text = React.useMemo(() => JSON.stringify(value, null, 2), [value]);
  return (
    <div className={cn("relative rounded-md border border-line bg-surface-2", className)}>
      <div className="absolute right-1 top-1">
        <CopyButton value={text} label="Copy payload" />
      </div>
      <div className="overflow-x-auto p-3 pl-6 pr-10 font-mono text-xs leading-5" role="region" aria-label="JSON payload">
        <Node value={value} depth={0} />
      </div>
    </div>
  );
}
