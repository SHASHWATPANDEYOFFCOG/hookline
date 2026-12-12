"use client";
import { ChevronRight } from "lucide-react";
import Link from "next/link";
import * as React from "react";
import type { Attempt } from "@/lib/api/types";
import { cn } from "@/lib/cn";
import { formatDateTime, formatDuration } from "@/lib/format";
import { outcomeStatus } from "@/lib/status";
import { CopyField } from "./states";
import { StatusBadge, toneText } from "./status-badge";
import { Button, Dialog, DialogContent, FormField, Input } from "./ui/primitives";

export function PageHeader({
  title,
  description,
  actions,
  crumbs,
  meta,
}: {
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
  crumbs?: { href: string; label: string }[];
  meta?: React.ReactNode;
}) {
  return (
    <div className="mb-5 flex flex-col gap-3">
      {crumbs && (
        <nav aria-label="Breadcrumb">
          <ol className="flex flex-wrap items-center gap-1 text-xs text-fg-subtle">
            {crumbs.map((c) => (
              <li key={c.href} className="flex items-center gap-1">
                <Link href={c.href} className="hover:text-fg">
                  {c.label}
                </Link>
                <ChevronRight size={12} aria-hidden />
              </li>
            ))}
          </ol>
        </nav>
      )}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="truncate text-lg font-semibold tracking-tight">{title}</h1>
          {description && <p className="mt-1 text-sm text-fg-muted">{description}</p>}
          {meta && <div className="mt-2 flex flex-wrap items-center gap-2">{meta}</div>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    </div>
  );
}

/** ConfirmDialog for destructive actions: the user must type the resource name. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmText,
  actionLabel,
  onConfirm,
  busy,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  title: string;
  description: React.ReactNode;
  confirmText: string;
  actionLabel: string;
  onConfirm: () => void;
  busy?: boolean;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={title} description={description}>
        <ConfirmBody confirmText={confirmText} actionLabel={actionLabel} onConfirm={onConfirm} busy={busy} onCancel={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

// Radix unmounts dialog content when closed, so the typed text resets on every open.
function ConfirmBody({ confirmText, actionLabel, onConfirm, busy, onCancel }: { confirmText: string; actionLabel: string; onConfirm: () => void; busy?: boolean; onCancel: () => void }) {
  const [typed, setTyped] = React.useState("");
  return (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (typed === confirmText) onConfirm();
          }}
        >
          <FormField id="confirm-text" label={`Type ${confirmText} to confirm`}>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" className="font-mono" />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button onClick={onCancel}>Cancel</Button>
            <Button type="submit" variant="danger" disabled={typed !== confirmText || busy}>
              {busy ? "Working…" : actionLabel}
            </Button>
          </div>
        </form>
  );
}

/** AttemptTimeline: one lane per endpoint, a marker per attempt coloured by outcome. */
export function AttemptTimeline({
  lanes,
  attempts,
  onSelect,
}: {
  lanes: { id: string; label: string }[];
  attempts: Attempt[];
  onSelect: (a: Attempt) => void;
}) {
  if (lanes.length === 0) return null;
  const times = attempts.map((a) => new Date(a.started_at).getTime());
  const t0 = times.length ? Math.min(...times) : 0;
  const t1 = times.length ? Math.max(...times) : 0;
  const span = Math.max(t1 - t0, 1);
  return (
    <div className="flex flex-col gap-2" role="list" aria-label="Delivery timeline by endpoint">
      {lanes.map((lane) => {
        const la = attempts.filter((a) => a.endpoint_id === lane.id);
        return (
          <div key={lane.id} role="listitem" className="grid grid-cols-1 items-center gap-2 sm:grid-cols-[minmax(0,220px)_1fr]">
            <span className="truncate font-mono text-xs text-fg-muted" title={lane.label}>
              {lane.label}
            </span>
            <div className="relative h-8 rounded-md border border-line bg-surface-2">
              <span aria-hidden className="absolute inset-x-2 top-1/2 h-px bg-line" />
              {la.length === 0 && <span className="absolute inset-0 flex items-center px-3 text-xs text-fg-subtle">No attempts yet</span>}
              {la.map((a) => {
                const pos = la.length === 1 && attempts.length === 1 ? 0.5 : (new Date(a.started_at).getTime() - t0) / span;
                const info = outcomeStatus(a.outcome);
                return (
                  <button
                    key={a.id}
                    type="button"
                    onClick={() => onSelect(a)}
                    className={cn(
                      "absolute top-1/2 h-4 w-4 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-surface animate-enter transition-state hover:scale-125",
                      info.tone === "success" ? "bg-success" : info.tone === "disabled" ? "bg-disabled" : "bg-failing",
                    )}
                    style={{ left: `calc(12px + ${pos} * (100% - 24px))` }}
                    aria-label={`Attempt ${a.attempt_no}: ${info.label}${a.status_code ? ` (HTTP ${a.status_code})` : ""} at ${formatDateTime(a.started_at)}`}
                  />
                );
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function AttemptDetail({ attempt, onOpenChange }: { attempt: Attempt | null; onOpenChange: (v: boolean) => void }) {
  return (
    <Dialog open={!!attempt} onOpenChange={onOpenChange}>
      {attempt && (
        <DialogContent title={`Attempt ${attempt.attempt_no}`} side="right" description={formatDateTime(attempt.started_at)}>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-fg-subtle">Outcome</dt>
            <dd>
              <StatusBadge info={outcomeStatus(attempt.outcome)} />
            </dd>
            <dt className="text-fg-subtle">Status code</dt>
            <dd className="tabular font-mono">{attempt.status_code ?? "—"}</dd>
            <dt className="text-fg-subtle">Duration</dt>
            <dd className="tabular">{formatDuration(attempt.duration_ms)}</dd>
            {attempt.error_detail && (
              <>
                <dt className="text-fg-subtle">Error</dt>
                <dd className={cn("break-words font-mono text-xs", toneText.failing)}>{attempt.error_detail}</dd>
              </>
            )}
          </dl>
          <section>
            <h3 className="mb-2 text-xs font-medium uppercase tracking-wide text-fg-subtle">Request headers</h3>
            <div className="flex flex-col gap-1.5">
              {attempt.request_headers ? (
                Object.entries(attempt.request_headers).map(([k, v]) => (
                  <div key={k}>
                    <p className="font-mono text-xs text-fg-subtle">{k}</p>
                    <CopyField value={v} label={k} />
                  </div>
                ))
              ) : (
                <p className="text-sm text-fg-muted">Not recorded.</p>
              )}
            </div>
          </section>
          <section>
            <h3 className="mb-2 text-xs font-medium uppercase tracking-wide text-fg-subtle">Response body (first 2 KB)</h3>
            <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md border border-line bg-surface-2 p-3 font-mono text-xs">
              {attempt.response_snippet || "(empty)"}
            </pre>
          </section>
        </DialogContent>
      )}
    </Dialog>
  );
}

export function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-xs text-fg-subtle">{label}</dt>
      <dd className="min-w-0 truncate text-sm">{children}</dd>
    </div>
  );
}
