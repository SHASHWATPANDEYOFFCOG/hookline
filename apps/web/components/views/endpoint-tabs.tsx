"use client";
// Secondary endpoint tabs, code-split from the endpoint page so forms, zod schemas and the
// virtualised table only load when an operator opens the tab (mobile Lighthouse TBT).
import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { Eye, KeyRound, RotateCcw } from "lucide-react";
import Link from "next/link";
import * as React from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import type * as z from "zod/mini";
import { AttemptDetail, ConfirmDialog, Field } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { CopyField, EmptyState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, CardHeader, FormField, ICON, Input, Select } from "@/components/ui/primitives";
import { ApiError, api, qs } from "@/lib/api/client";
import { useApiMutation, useEndpointAttempts, useReplayJob } from "@/lib/api/hooks";
import type { Attempt, ReplayJob } from "@/lib/api/types";
import { formatDateTime, formatDuration, formatNumber, formatRelative } from "@/lib/format";
import { replaySchema } from "@/lib/schemas";
import { outcomeOrder, outcomeStatus } from "@/lib/status";

const attemptColumns: ColumnDef<Attempt, unknown>[] = [
  { accessorKey: "started_at", header: "Time", cell: (c) => <time className="font-mono text-xs">{formatDateTime(c.getValue() as string)}</time> },
  { accessorKey: "outcome", header: "Outcome", cell: (c) => <StatusBadge info={outcomeStatus(c.getValue() as string)} /> },
  { accessorKey: "status_code", header: "HTTP", cell: (c) => <span className="tabular font-mono">{(c.getValue() as number) ?? "—"}</span> },
  { accessorKey: "duration_ms", header: "Duration", cell: (c) => <span className="tabular">{formatDuration(c.getValue() as number)}</span> },
  { accessorKey: "attempt_no", header: "Attempt #", cell: (c) => <span className="tabular">{c.getValue() as number}</span> },
  {
    accessorKey: "message_id",
    header: "Message",
    enableSorting: false,
    cell: (c) => (
      <Link href={`/messages/${c.getValue()}`} onClick={(e) => e.stopPropagation()} className="font-mono text-xs text-accent-text hover:underline">
        {String(c.getValue()).slice(0, 8)}…
      </Link>
    ),
  },
];

export function AttemptsTab({ epId }: { epId: string }) {
  const [outcome, setOutcome] = React.useState("");
  const q = useEndpointAttempts(epId, outcome || undefined);
  const [sel, setSel] = React.useState<Attempt | null>(null);
  return (
    <Card>
      <DataTable
        caption="Delivery attempts"
        columns={attemptColumns}
        data={q.data?.pages.flatMap((p) => p.data)}
        loading={q.isLoading}
        error={q.error}
        onRetry={() => q.refetch()}
        getRowId={(a) => a.id}
        onRowClick={setSel}
        rowLabel={(a) => `Attempt ${a.attempt_no} at ${formatDateTime(a.started_at)}`}
        virtualize
        hasMore={q.hasNextPage}
        loadingMore={q.isFetchingNextPage}
        onLoadMore={() => q.fetchNextPage()}
        toolbar={
          <>
            <label htmlFor="outcome-filter" className="text-sm text-fg-muted">
              Outcome
            </label>
            <Select id="outcome-filter" value={outcome} onChange={(e) => setOutcome(e.target.value)} className="w-44">
              <option value="">All outcomes</option>
              {outcomeOrder.map((o) => (
                <option key={o} value={o}>
                  {outcomeStatus(o).label}
                </option>
              ))}
            </Select>
          </>
        }
        empty={<EmptyState title={outcome ? "No attempts with this outcome." : "No delivery attempts yet."} />}
      />
      <AttemptDetail attempt={sel} onOpenChange={(v) => !v && setSel(null)} />
    </Card>
  );
}

export function SecretTab({ base }: { base: string }) {
  const [revealed, setRevealed] = React.useState<{ secret: string; created_at: string; previous: { created_at: string; expires_at: string | null }[] | null } | null>(null);
  const [confirm, setConfirm] = React.useState(false);
  const reveal = useApiMutation(() => api<NonNullable<typeof revealed>>(`${base}/secret`));
  const rotate = useApiMutation(() => api<{ secret: string; previous_secret_expires_at: string }>(`${base}/rotate-secret`, { method: "POST" }));
  return (
    <Card>
      <CardHeader title="Signing secret" description="Used for Standard Webhooks HMAC signatures. Revealing it is recorded in the audit log." />
      <div className="flex flex-col gap-4 p-4">
        {revealed ? (
          <>
            <CopyField value={revealed.secret} label="signing secret" />
            <p className="text-xs text-fg-subtle">Created {formatDateTime(revealed.created_at)}</p>
            {revealed.previous && revealed.previous.length > 0 && (
              <p className="rounded-md border border-retrying/30 bg-retrying-soft px-3 py-2 text-sm text-retrying">
                A previous secret is still signing until {formatDateTime(revealed.previous[0].expires_at)}. Deliveries carry both signatures until then.
              </p>
            )}
          </>
        ) : (
          <div>
            <Button onClick={() => reveal.mutate(undefined, { onSuccess: setRevealed })} disabled={reveal.isPending}>
              <Eye {...ICON} aria-hidden /> Reveal secret
            </Button>
          </div>
        )}
        <div className="border-t border-line pt-4">
          <h3 className="text-sm font-medium">Rotate secret</h3>
          <p className="mt-1 max-w-prose text-sm text-fg-muted">
            A new secret takes effect immediately. For 24 hours every delivery is signed with both the new and the old secret, so your customer can switch at their own pace without
            rejecting any webhook.
          </p>
          <Button className="mt-3" onClick={() => setConfirm(true)}>
            <KeyRound {...ICON} aria-hidden /> Rotate secret
          </Button>
        </div>
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Rotate signing secret"
        description="The old secret keeps working for 24 hours."
        confirmText="rotate"
        actionLabel="Rotate"
        busy={rotate.isPending}
        onConfirm={() =>
          rotate.mutate(undefined, {
            onSuccess: async () => {
              setConfirm(false);
              toast.success("Secret rotated");
              setRevealed(await api(`${base}/secret`));
            },
          })
        }
      />
    </Card>
  );
}

type ReplayForm = z.infer<typeof replaySchema>;

function toLocalInput(d: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function ReplayTab({ base }: { base: string }) {
  const now = new Date();
  const { register, handleSubmit, watch, formState } = useForm<ReplayForm>({
    resolver: zodResolver(replaySchema),
    // datetime-local has minute precision: round the end UP so the current minute is included
    // (the server caps every replay at the moment the job is created anyway).
    defaultValues: { since: toLocalInput(new Date(now.getTime() - 86_400_000)), until: toLocalInput(new Date(now.getTime() + 60_000)), statuses: ["dead"] },
  });
  const [jobId, setJobId] = React.useState<string | null>(null);
  const [count, setCount] = React.useState<number | null>(null);
  const job = useReplayJob(jobId);
  const v = watch();
  const create = useApiMutation((b: { since: string; until: string; statuses: string[] }) => api<ReplayJob>(`${base}/replay`, { method: "POST", body: b }));
  const iso = (s: string) => new Date(s).toISOString();
  const statuses = Array.isArray(v.statuses) ? v.statuses : v.statuses ? [v.statuses] : [];
  React.useEffect(() => {
    setCount(null);
    if (!v.since || !v.until || statuses.length === 0 || new Date(v.since) >= new Date(v.until)) return;
    const ctrl = new AbortController();
    const t = setTimeout(() => {
      api<{ count: number }>(`${base}/replay/preview${qs({ since: iso(v.since), until: iso(v.until), statuses: statuses.join(",") })}`, { signal: ctrl.signal })
        .then((r) => setCount(r.count))
        .catch(() => {});
    }, 300);
    return () => (clearTimeout(t), ctrl.abort());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [v.since, v.until, statuses.join(","), base]);
  return (
    <Card>
      <CardHeader title="Replay deliveries" description="Re-queue tasks from a time window. Copies keep the original webhook-id so receivers can deduplicate." />
      <form
        className="flex flex-col gap-4 p-4"
        noValidate
        onSubmit={handleSubmit(async (f) => {
          try {
            const j = await create.mutateAsync({ since: iso(f.since), until: iso(f.until), statuses: f.statuses });
            setJobId(j.id);
            toast.success("Replay queued");
          } catch (e) {
            toast.error(e instanceof ApiError ? (e.problem.detail ?? e.problem.title) : "Failed");
          }
        })}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField id="replay-since" label="From" error={formState.errors.since?.message}>
            <Input type="datetime-local" {...register("since")} />
          </FormField>
          <FormField id="replay-until" label="To" error={formState.errors.until?.message}>
            <Input type="datetime-local" {...register("until")} />
          </FormField>
        </div>
        <fieldset>
          <legend className="mb-2 text-sm font-medium">Task statuses</legend>
          <div className="flex flex-wrap gap-4">
            {(["dead", "succeeded", "cancelled"] as const).map((s) => (
              <label key={s} className="flex items-center gap-2 text-sm">
                <input type="checkbox" value={s} {...register("statuses")} className="accent-[var(--color-accent)]" /> {s}
              </label>
            ))}
          </div>
          {formState.errors.statuses && <p className="mt-1 text-xs text-failing">{formState.errors.statuses.message}</p>}
        </fieldset>
        <p className="text-sm text-fg-muted" aria-live="polite">
          {count === null ? "Counting matching tasks…" : <><span className="tabular font-semibold text-fg">{formatNumber(count)}</span> tasks will be re-queued.</>}
        </p>
        <div>
          <Button type="submit" variant="primary" disabled={create.isPending || count === 0}>
            <RotateCcw {...ICON} aria-hidden /> Replay {count ? formatNumber(count) : ""} tasks
          </Button>
        </div>
        {job.data && (
          <div className="rounded-md border border-line bg-surface-2 p-3" aria-live="polite">
            <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <Field label="State">{job.data.state}</Field>
              <Field label="Tasks created">
                <span className="tabular">{formatNumber(job.data.tasks_created)}</span>
              </Field>
              <Field label="Started">{formatRelative(job.data.started_at)}</Field>
              <Field label="Finished">{formatRelative(job.data.finished_at)}</Field>
            </dl>
            {count ? (
              <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-surface-3" role="progressbar" aria-valuemin={0} aria-valuemax={count} aria-valuenow={job.data.tasks_created} aria-label="Replay progress">
                <div className="h-full bg-accent transition-state" style={{ width: `${Math.min(100, (job.data.tasks_created / count) * 100)}%` }} />
              </div>
            ) : null}
          </div>
        )}
      </form>
    </Card>
  );
}
