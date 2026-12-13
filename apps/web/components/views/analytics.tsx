"use client";
import type { ColumnDef } from "@tanstack/react-table";
import { Ban, CircleCheck, Siren, TriangleAlert, Zap, type LucideIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import * as React from "react";
import { LazyOutcomeChart } from "@/components/charts-lazy";
import { PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { KpiCard } from "@/components/kpi-card";
import { EmptyState, ErrorState } from "@/components/states";
import { StatusBadge, toneText } from "@/components/status-badge";
import { Button, Card, CardHeader, Select, Skeleton } from "@/components/ui/primitives";
import { useAnalytics, useIncidents } from "@/lib/api/hooks";
import type { EndpointHealth, Incident } from "@/lib/api/types";
import { cn } from "@/lib/cn";
import { formatDateTime, formatDuration, formatNumber, formatPercent, formatRelative } from "@/lib/format";
import { endpointStatus, successTone, type Tone } from "@/lib/status";

const columns: ColumnDef<EndpointHealth, unknown>[] = [
  { accessorKey: "url", header: "Endpoint", cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}</span> },
  { accessorKey: "application_name", header: "Application" },
  { accessorKey: "status", header: "Status", cell: (c) => <StatusBadge info={endpointStatus(c.getValue() as string)} /> },
  {
    id: "failures",
    accessorFn: (e) => e.attempts - e.successes,
    header: "Failures",
    cell: (c) => <span className={cn("tabular", (c.getValue() as number) > 0 && toneText.failing)}>{formatNumber(c.getValue() as number)}</span>,
  },
  {
    accessorKey: "success_rate",
    header: "Success",
    cell: (c) => {
      const v = c.getValue() as number | null;
      return <span className={cn("tabular", toneText[successTone(v)])}>{formatPercent(v)}</span>;
    },
  },
  { accessorKey: "attempts", header: "Attempts", cell: (c) => <span className="tabular">{formatNumber(c.getValue() as number)}</span> },
  { accessorKey: "p95_ms", header: "p95 latency", cell: (c) => <span className="tabular">{(c.row.original.attempts ? formatDuration(c.getValue() as number) : "—")}</span> },
  { accessorKey: "dead", header: "Dead-lettered", cell: (c) => <span className={cn("tabular", (c.getValue() as number) > 0 && toneText.failing)}>{formatNumber(c.getValue() as number)}</span> },
];

const incidentInfo: Record<Incident["action"], { label: string; icon: LucideIcon; tone: Tone }> = {
  "breaker.opened": { label: "Breaker opened: deliveries deferred", icon: Zap, tone: "failing" },
  "breaker.reopened": { label: "Probe failed: breaker re-opened", icon: Zap, tone: "failing" },
  "breaker.closed": { label: "Breaker closed: endpoint recovered", icon: CircleCheck, tone: "success" },
  "endpoint.failing": { label: "Endpoint started failing", icon: TriangleAlert, tone: "retrying" },
  "endpoint.auto_disabled": { label: "Auto-disabled after failing continuously", icon: Ban, tone: "disabled" },
  "endpoint.disabled_gone": { label: "Disabled: endpoint returned 410 Gone", icon: Ban, tone: "disabled" },
};

export function AnalyticsView() {
  const router = useRouter();
  const [win, setWin] = React.useState<"24h" | "7d">("24h");
  const q = useAnalytics(win);
  const inc = useIncidents();
  const d = q.data;
  const incidents = inc.data?.pages.flatMap((p) => p.data) ?? [];
  return (
    <>
      <PageHeader
        title="Analytics"
        description="Delivery quality across every endpoint, and the incidents Hookline handled."
        actions={
          <>
            <label htmlFor="analytics-window" className="text-sm text-fg-muted">
              Window
            </label>
            <Select id="analytics-window" value={win} onChange={(e) => setWin(e.target.value as typeof win)} className="w-32">
              <option value="24h">24 hours</option>
              <option value="7d">7 days</option>
            </Select>
          </>
        }
      />
      {q.isError ? (
        <Card>
          <ErrorState error={q.error} onRetry={() => q.refetch()} />
        </Card>
      ) : (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <KpiCard loading={q.isLoading} label="Attempts" value={formatNumber(d?.attempts)} hint={`Last ${win === "24h" ? "24 hours" : "7 days"}`} />
            <KpiCard loading={q.isLoading} label="Success rate" value={formatPercent(d?.success_rate)} tone={successTone(d?.success_rate ?? null)} hint={`${formatNumber(d?.successes)} succeeded`} />
            <KpiCard loading={q.isLoading} label="Latency p50 / p95" value={d ? `${formatDuration(d.latency_ms.p50)} / ${formatDuration(d.latency_ms.p95)}` : "—"} hint={d ? `p99 ${formatDuration(d.latency_ms.p99)}` : undefined} />
            <KpiCard
              loading={q.isLoading}
              label="Endpoints with failures"
              value={d ? formatNumber(d.endpoints.filter((e) => e.attempts > e.successes).length) : "—"}
              tone={d && d.endpoints.some((e) => e.attempts > e.successes) ? "failing" : "neutral"}
              hint={d ? `of ${formatNumber(d.endpoints.length)}` : undefined}
            />
          </div>
          <div className="grid gap-4 xl:grid-cols-3">
            <Card className="min-w-0 xl:col-span-2">
              <CardHeader title="Attempts by outcome" description={win === "24h" ? "Hourly" : "Every 6 hours"} />
              <div className="p-4">
                {q.isLoading ? <Skeleton className="h-64 w-full" /> : d && d.outcome_series.length > 0 ? <LazyOutcomeChart series={d.outcome_series} /> : <EmptyState title="No delivery attempts in this window." />}
              </div>
            </Card>
            <Card className="min-w-0">
              <CardHeader title="Incidents" description="Recorded automatically by workers and the janitor" />
              {inc.isLoading ? (
                <div className="flex flex-col gap-3 p-4">
                  {[0, 1, 2].map((i) => (
                    <Skeleton key={i} className="h-10 w-full" />
                  ))}
                </div>
              ) : inc.isError ? (
                <ErrorState error={inc.error} onRetry={() => inc.refetch()} />
              ) : incidents.length === 0 ? (
                <EmptyState icon={Siren} title="No incidents: no breaker has tripped and no endpoint was disabled." />
              ) : (
                <ol className="max-h-96 divide-y divide-line overflow-y-auto" aria-label="Incidents, newest first">
                  {incidents.map((i) => {
                    const info = incidentInfo[i.action];
                    const body = (
                      <>
                        <info.icon size={16} strokeWidth={1.75} className={cn("mt-0.5 shrink-0", toneText[info.tone])} aria-hidden />
                        <div className="min-w-0">
                          <p className="text-sm">{info.label}</p>
                          <p className="truncate font-mono text-xs text-fg-subtle">{i.endpoint_url ?? "endpoint deleted"}</p>
                          <time className="text-xs text-fg-subtle" dateTime={i.created_at} title={formatDateTime(i.created_at)}>
                            {formatRelative(i.created_at)}
                          </time>
                        </div>
                      </>
                    );
                    return (
                      <li key={i.id}>
                        {i.endpoint_url && i.application_id ? (
                          <Link href={`/apps/${i.application_id}/endpoints/${i.endpoint_id}`} className="flex gap-3 px-4 py-3 transition-state hover:bg-surface-2">
                            {body}
                          </Link>
                        ) : (
                          <div className="flex gap-3 px-4 py-3">{body}</div>
                        )}
                      </li>
                    );
                  })}
                </ol>
              )}
              {inc.hasNextPage && (
                <div className="flex justify-center border-t border-line p-2">
                  <Button size="sm" variant="ghost" onClick={() => inc.fetchNextPage()} disabled={inc.isFetchingNextPage}>
                    Load more
                  </Button>
                </div>
              )}
            </Card>
          </div>
          <Card>
            <CardHeader title="Endpoints by failures" description="Worst first; select a row for its attempt log" />
            <DataTable
              caption="Endpoint health"
              columns={columns}
              data={d?.endpoints}
              loading={q.isLoading}
              error={q.error}
              onRetry={() => q.refetch()}
              getRowId={(e) => e.endpoint_id}
              onRowClick={(e) => router.push(`/apps/${e.application_id}/endpoints/${e.endpoint_id}`)}
              rowLabel={(e) => `Open endpoint ${e.url}`}
              empty={<EmptyState title="No endpoints yet." />}
            />
          </Card>
        </div>
      )}
    </>
  );
}
