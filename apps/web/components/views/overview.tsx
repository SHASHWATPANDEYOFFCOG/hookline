"use client";
import { AlertTriangle, CheckCircle2, Send } from "lucide-react";
import Link from "next/link";
import { LazyOutcomeChart } from "@/components/charts-lazy";
import { PageHeader } from "@/components/common";
import { KpiCard } from "@/components/kpi-card";
import { EmptyState, ErrorState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, CardHeader, Skeleton } from "@/components/ui/primitives";
import { useOverview } from "@/lib/api/hooks";
import { delta, formatDuration, formatNumber, formatPercent, formatRelative } from "@/lib/format";
import { endpointStatus, successTone } from "@/lib/status";

export function OverviewView() {
  const q = useOverview();
  const d = q.data;
  const loading = q.isLoading;
  return (
    <>
      <PageHeader
        title="Overview"
        description="Delivery health for this workspace over the last 24 hours."
        meta={d && <span className="text-xs text-fg-subtle">Updated {formatRelative(d.generated_at)} · refreshes every 10 s</span>}
      />
      {q.isError ? (
        <Card>
          <ErrorState error={q.error} onRetry={() => q.refetch()} />
        </Card>
      ) : (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
            <KpiCard loading={loading} label="Messages (24 h)" value={formatNumber(d?.current.messages)} delta={d ? delta(d.current.messages, d.previous.messages) : undefined} />
            <KpiCard
              loading={loading}
              label="Success rate"
              value={formatPercent(d?.current.success_rate)}
              tone={successTone(d?.current.success_rate ?? null)}
              delta={d ? delta(d.current.success_rate, d.previous.success_rate) : undefined}
            />
            <KpiCard
              loading={loading}
              label="Delivery lag p95"
              value={formatDuration(d?.current.lag_p95_ms)}
              higherIsBetter={false}
              delta={d ? delta(d.current.lag_p95_ms, d.previous.lag_p95_ms) : undefined}
            />
            <KpiCard loading={loading} label="Pending tasks" value={formatNumber(d?.pending_tasks)} hint="Queued or in flight now" />
            <KpiCard
              loading={loading}
              label="Open breakers"
              value={d?.open_breakers == null ? "—" : formatNumber(d.open_breakers)}
              tone={d?.open_breakers ? "failing" : "neutral"}
              hint={d && d.open_breakers == null ? "Unavailable without Redis" : "Endpoints being protected"}
            />
          </div>
          <div className="grid gap-4 xl:grid-cols-3">
            <Card className="xl:col-span-2">
              <CardHeader title="Attempts by outcome" description="Hourly, last 24 hours" />
              <div className="p-4">
                {loading ? (
                  <Skeleton className="h-64 w-full" />
                ) : d && d.outcome_series.length > 0 ? (
                  <LazyOutcomeChart series={d.outcome_series} />
                ) : (
                  <EmptyState
                    icon={Send}
                    title="No delivery attempts in the last 24 hours. Publish a message to see outcomes here."
                    action={
                      <Button asChild size="sm" variant="primary">
                        <Link href="/apps">Go to applications</Link>
                      </Button>
                    }
                  />
                )}
              </div>
            </Card>
            <Card>
              <CardHeader title="Needs attention" description="Failing, paused or disabled endpoints" />
              {loading ? (
                <div className="flex flex-col gap-3 p-4">
                  {[0, 1, 2].map((i) => (
                    <Skeleton key={i} className="h-10 w-full" />
                  ))}
                </div>
              ) : d && d.needs_attention.length > 0 ? (
                <ul className="divide-y divide-line">
                  {d.needs_attention.map((a) => (
                    <li key={a.endpoint_id}>
                      <Link href={`/apps/${a.application_id}/endpoints/${a.endpoint_id}`} className="flex flex-col gap-1.5 px-4 py-3 transition-state hover:bg-surface-2">
                        <div className="flex items-center justify-between gap-2">
                          <span className="truncate font-mono text-xs">{a.url}</span>
                          <StatusBadge info={a.failing_since && a.status === "active" ? { tone: "failing", label: "Failing", icon: "x" } : endpointStatus(a.status)} />
                        </div>
                        <p className="flex items-center gap-1.5 text-xs text-fg-muted">
                          <AlertTriangle size={12} aria-hidden className="shrink-0" />
                          <span className="truncate">{a.reason}</span>
                        </p>
                        <p className="text-xs text-fg-subtle">{a.application_name}{a.failing_since ? ` · failing since ${formatRelative(a.failing_since)}` : ""}</p>
                      </Link>
                    </li>
                  ))}
                </ul>
              ) : (
                <EmptyState icon={CheckCircle2} title="Every endpoint is active and healthy." />
              )}
            </Card>
          </div>
        </div>
      )}
    </>
  );
}
