"use client";
import { AlertTriangle, Check, Copy, Inbox, type LucideIcon } from "lucide-react";
import * as React from "react";
import { ApiError } from "@/lib/api/client";
import { cn } from "@/lib/cn";
import { Button, ICON, Skeleton } from "./ui/primitives";

/** EmptyState: icon, one sentence, one primary action. */
export function EmptyState({ icon: Icon = Inbox, title, action, className }: { icon?: LucideIcon; title: string; action?: React.ReactNode; className?: string }) {
  return (
    <div className={cn("flex flex-col items-center justify-center gap-3 px-6 py-12 text-center", className)} role="status">
      <span className="flex h-10 w-10 items-center justify-center rounded-lg border border-line bg-surface-2 text-fg-muted">
        <Icon {...ICON} aria-hidden />
      </span>
      <p className="max-w-sm text-sm text-fg-muted">{title}</p>
      {action}
    </div>
  );
}

/** ErrorState: message, request ID (quote it when reporting) and retry. */
export function ErrorState({ error, onRetry, className }: { error: unknown; onRetry?: () => void; className?: string }) {
  const p = error instanceof ApiError ? error.problem : null;
  const message = p?.detail || p?.title || (error instanceof Error ? error.message : "Something went wrong.");
  return (
    <div className={cn("flex flex-col items-center justify-center gap-3 px-6 py-10 text-center", className)} role="alert">
      <span className="flex h-10 w-10 items-center justify-center rounded-lg border border-failing/30 bg-failing-soft text-failing">
        <AlertTriangle {...ICON} aria-hidden />
      </span>
      <div>
        <p className="text-sm font-medium text-fg">Could not load this view</p>
        <p className="mt-1 max-w-md text-sm text-fg-muted">{message}</p>
        {p?.request_id && (
          <p className="mt-2 font-mono text-xs text-fg-subtle">
            request_id <span className="select-all">{p.request_id}</span>
          </p>
        )}
      </div>
      {onRetry && (
        <Button size="sm" onClick={onRetry}>
          Retry
        </Button>
      )}
    </div>
  );
}

export function TableSkeleton({ rows = 6, cols = 4 }: { rows?: number; cols?: number }) {
  return (
    <div className="divide-y divide-line" aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }).map((_, r) => (
        <div key={r} className="grid gap-4 px-4 py-3" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
          {Array.from({ length: cols }).map((_, c) => (
            <Skeleton key={c} className={c === 0 ? "w-3/4" : "w-1/2"} />
          ))}
        </div>
      ))}
    </div>
  );
}

/** CopyButton copies text and confirms with a check icon (and an aria-live message). */
export function CopyButton({ value, label = "Copy" }: { value: string; label?: string }) {
  const [copied, setCopied] = React.useState(false);
  return (
    <Button
      size="icon"
      variant="ghost"
      aria-label={copied ? "Copied" : label}
      onClick={async () => {
        await navigator.clipboard.writeText(value);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
    >
      {copied ? <Check {...ICON} className="text-success" aria-hidden /> : <Copy {...ICON} aria-hidden />}
      <span className="sr-only" aria-live="polite">
        {copied ? "Copied to clipboard" : ""}
      </span>
    </Button>
  );
}

/** CopyField shows a monospace value with a copy button; optional masking. */
export function CopyField({ value, label, masked }: { value: string; label: string; masked?: boolean }) {
  return (
    <div className="flex items-center gap-1 rounded-md border border-line bg-surface-2 pl-2.5">
      <span className="sr-only">{label}</span>
      <code className="min-w-0 flex-1 truncate py-1.5 font-mono text-xs text-fg">{masked ? "•".repeat(Math.min(value.length, 40)) : value}</code>
      <CopyButton value={value} label={`Copy ${label}`} />
    </div>
  );
}
