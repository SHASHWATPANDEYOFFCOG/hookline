"use client";
import Link from "next/link";
import { useParams } from "next/navigation";
import * as React from "react";
import { AttemptDetail, AttemptTimeline, Field, PageHeader } from "@/components/common";
import { JsonViewer } from "@/components/json-viewer";
import { CopyField, EmptyState, ErrorState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Card, CardHeader, Skeleton } from "@/components/ui/primitives";
import { useMessage, useMessageAttempts } from "@/lib/api/hooks";
import type { Attempt } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/format";
import { taskDisplay } from "@/lib/status";

export function MessageDetailView() {
  const { msgId } = useParams<{ msgId: string }>();
  const m = useMessage(msgId);
  const at = useMessageAttempts(msgId);
  const [sel, setSel] = React.useState<Attempt | null>(null);
  if (m.isError) return <ErrorState error={m.error} onRetry={() => m.refetch()} />;
  const d = m.data;
  const lanes = (d?.tasks ?? []).map((t) => ({ id: t.endpoint_id, label: t.endpoint_url }));
  const uniqueLanes = lanes.filter((l, i) => lanes.findIndex((x) => x.id === l.id) === i);
  return (
    <>
      <PageHeader
        crumbs={[{ href: "/messages", label: "Messages" }]}
        title={d ? <span className="font-mono">{d.event_type}</span> : <Skeleton className="h-6 w-48" />}
        meta={d && <span className="text-xs text-fg-subtle">Published {formatRelative(d.created_at)} · {formatDateTime(d.created_at)}</span>}
      />
      <div className="grid gap-4 xl:grid-cols-5">
        <div className="flex flex-col gap-4 xl:col-span-3">
          <Card>
            <CardHeader title="Fan-out timeline" description="One lane per endpoint; each marker is an attempt. Select a marker for details." />
            <div className="p-4">
              {m.isLoading || at.isLoading ? (
                <Skeleton className="h-24 w-full" />
              ) : uniqueLanes.length === 0 ? (
                <EmptyState title="No endpoint was subscribed to this event when it was published." />
              ) : (
                <AttemptTimeline lanes={uniqueLanes} attempts={at.data?.data ?? []} onSelect={setSel} />
              )}
            </div>
          </Card>
          <Card>
            <CardHeader title="Deliveries" description="Task state per endpoint" />
            {m.isLoading ? (
              <Skeleton className="m-4 h-20" />
            ) : (
              <ul className="divide-y divide-line">
                {d?.tasks.map((t) => (
                  <li key={t.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    <div className="min-w-0">
                      <Link href={`/apps/${d.application_id}/endpoints/${t.endpoint_id}`} className="block truncate font-mono text-xs text-accent-text hover:underline">
                        {t.endpoint_url}
                      </Link>
                      <p className="mt-0.5 text-xs text-fg-subtle tabular">
                        {t.attempt_count} attempt{t.attempt_count === 1 ? "" : "s"}
                        {t.last_status_code ? ` · last HTTP ${t.last_status_code}` : ""}
                        {t.status === "pending" ? ` · next ${formatRelative(t.next_attempt_at)}` : ""}
                        {t.replay_of ? " · replay" : ""}
                      </p>
                    </div>
                    <StatusBadge info={taskDisplay(t.status, t.attempt_count)} />
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>
        <div className="flex flex-col gap-4 xl:col-span-2">
          <Card>
            <CardHeader title="Identifiers" />
            <dl className="flex flex-col gap-3 p-4">
              <Field label="Message ID">{d ? <CopyField value={d.id} label="message ID" /> : <Skeleton />}</Field>
              <Field label="webhook-id header (stable across retries)">{d ? <CopyField value={d.webhook_id} label="webhook-id" /> : <Skeleton />}</Field>
            </dl>
          </Card>
          <Card>
            <CardHeader title="Payload" description="Read-only, rendered as text" />
            <div className="p-4">{d ? <JsonViewer value={d.payload} /> : <Skeleton className="h-32 w-full" />}</div>
          </Card>
        </div>
      </div>
      <AttemptDetail attempt={sel} onOpenChange={(v) => !v && setSel(null)} />
    </>
  );
}
