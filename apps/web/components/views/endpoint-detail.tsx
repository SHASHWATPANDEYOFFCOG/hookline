"use client";
import { History, Pause, Pencil, Play, Send, Trash2 } from "lucide-react";
import dynamic from "next/dynamic";
import { useParams, useRouter } from "next/navigation";
import * as React from "react";
import { toast } from "sonner";
import { LazySuccessLatencyCharts } from "@/components/charts-lazy";
import { ConfirmDialog, PageHeader } from "@/components/common";
import { KpiCard } from "@/components/kpi-card";
import { EmptyState, ErrorState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, CardHeader, ICON, Select, Skeleton, Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/primitives";
import { ApiError, api } from "@/lib/api/client";
import { useApiMutation, useEndpoint, useEndpointStats, useMe } from "@/lib/api/hooks";
import { formatDateTime, formatDuration, formatNumber, formatPercent } from "@/lib/format";
import { breakerStatus, endpointStatus, successTone } from "@/lib/status";
import { canWrite } from "@/lib/roles";

const tabFallback = <Skeleton className="h-64 w-full" />;
const AttemptsTab = dynamic(() => import("./endpoint-tabs").then((m) => m.AttemptsTab), { loading: () => tabFallback });
const SecretTab = dynamic(() => import("./endpoint-tabs").then((m) => m.SecretTab), { loading: () => tabFallback });
const ReplayTab = dynamic(() => import("./endpoint-tabs").then((m) => m.ReplayTab), { loading: () => tabFallback });
const EndpointSheet = dynamic(() => import("./app-detail").then((m) => m.EndpointSheet));

export function EndpointDetailView() {
  const { appId, epId } = useParams<{ appId: string; epId: string }>();
  const router = useRouter();
  const me = useMe();
  const ep = useEndpoint(appId, epId);
  const [edit, setEdit] = React.useState(false);
  const [del, setDel] = React.useState(false);
  const role = me.data?.role;
  const writable = canWrite(role);
  const admin = role === "admin" || role === "owner";
  const base = `/v1/apps/${appId}/endpoints/${epId}`;
  const inv = [["endpoint", epId], ["endpoints", appId], ["overview"]];
  const status = useApiMutation((action: "pause" | "resume") => api(`${base}/${action}`, { method: "POST" }), inv);
  const test = useApiMutation(() => api<{ message_id: string }>(`${base}/test`, { method: "POST" }), [["endpoint-stats", epId]]);
  const remove = useApiMutation(() => api(base, { method: "DELETE" }), [["endpoints", appId]]);

  if (ep.isError) return <ErrorState error={ep.error} onRetry={() => ep.refetch()} />;
  const e = ep.data;
  return (
    <>
      <PageHeader
        crumbs={[
          { href: "/apps", label: "Applications" },
          { href: `/apps/${appId}`, label: "Application" },
        ]}
        title={e ? <span className="font-mono text-md">{e.url}</span> : <Skeleton className="h-6 w-80" />}
        meta={
          !e ? (
            <Skeleton className="h-6 w-64" />
          ) : (
            <>
              <StatusBadge info={e.failing_since && e.status === "active" ? { tone: "failing", label: "Failing", icon: "x" } : endpointStatus(e.status)} />
              <span className="flex items-center gap-1.5 text-xs text-fg-subtle">
                Breaker <StatusBadge info={breakerStatus(e.breaker_state)} />
              </span>
              <span className="text-xs text-fg-subtle tabular">{e.rate_limit_per_sec}/s limit</span>
            </>
          )
        }
        actions={
          e &&
          writable && (
            <>
              {e.status === "active" ? (
                <Button onClick={() => status.mutate("pause", { onSuccess: () => toast.success("Endpoint paused; tasks are kept") })} disabled={status.isPending}>
                  <Pause {...ICON} aria-hidden /> Pause
                </Button>
              ) : (
                <Button onClick={() => status.mutate("resume", { onSuccess: () => toast.success("Endpoint resumed") })} disabled={status.isPending}>
                  <Play {...ICON} aria-hidden /> Resume
                </Button>
              )}
              <Button
                disabled={test.isPending || e.status === "disabled"}
                onClick={() =>
                  test.mutate(undefined, {
                    onSuccess: (r) => toast.success("Test event queued", { action: { label: "View", onClick: () => router.push(`/messages/${r.message_id}`) } }),
                    onError: (err) => toast.error(err instanceof ApiError ? (err.problem.detail ?? err.problem.title) : "Failed"),
                  })
                }
              >
                <Send {...ICON} aria-hidden /> Send test event
              </Button>
              <Button variant="ghost" size="icon" onClick={() => setEdit(true)} aria-label="Edit endpoint">
                <Pencil {...ICON} aria-hidden />
              </Button>
              <Button variant="ghost" size="icon" onClick={() => setDel(true)} aria-label="Delete endpoint">
                <Trash2 {...ICON} aria-hidden />
              </Button>
            </>
          )
        }
      />
      {e?.status === "disabled" && (
        <div role="alert" className="mb-4 rounded-md border border-failing/30 bg-failing-soft px-4 py-3 text-sm text-failing">
          <strong className="font-semibold">Disabled.</strong> {e.disabled_reason ?? "No reason recorded."} New messages are not delivered here until it is resumed.
        </div>
      )}
      <Tabs defaultValue="overview">
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="attempts">Attempts</TabsTrigger>
          {admin && <TabsTrigger value="secret">Secret</TabsTrigger>}
          {writable && <TabsTrigger value="replay">Replay</TabsTrigger>}
        </TabsList>
        <TabsContent value="overview" className="pt-4">
          <OverviewTab appId={appId} epId={epId} />
        </TabsContent>
        <TabsContent value="attempts" className="pt-4">
          <AttemptsTab epId={epId} />
        </TabsContent>
        {admin && (
          <TabsContent value="secret" className="pt-4">
            <SecretTab base={base} />
          </TabsContent>
        )}
        {writable && (
          <TabsContent value="replay" className="pt-4">
            <ReplayTab base={base} />
          </TabsContent>
        )}
      </Tabs>
      {e && edit && <EndpointSheet appId={appId} open={edit} onOpenChange={setEdit} existing={e} />}
      {e && (
        <ConfirmDialog
          open={del}
          onOpenChange={setDel}
          title="Delete endpoint"
          description="Pending deliveries to this endpoint are discarded. This cannot be undone."
          confirmText={new URL(e.url).hostname}
          actionLabel="Delete endpoint"
          busy={remove.isPending}
          onConfirm={() => remove.mutate(undefined, { onSuccess: () => (toast.success("Endpoint deleted"), router.push(`/apps/${appId}`)) })}
        />
      )}
    </>
  );
}

function OverviewTab({ appId, epId }: { appId: string; epId: string }) {
  const [win, setWin] = React.useState<"1h" | "24h" | "7d">("24h");
  const s = useEndpointStats(appId, epId, win);
  const d = s.data;
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-end gap-2">
        <label htmlFor="stats-window" className="text-sm text-fg-muted">
          Window
        </label>
        <Select id="stats-window" value={win} onChange={(e) => setWin(e.target.value as typeof win)} className="w-28">
          <option value="1h">1 hour</option>
          <option value="24h">24 hours</option>
          <option value="7d">7 days</option>
        </Select>
      </div>
      {s.isError ? (
        <Card>
          <ErrorState error={s.error} onRetry={() => s.refetch()} />
        </Card>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <KpiCard loading={s.isLoading} label="Success rate" value={formatPercent(d?.success_rate)} tone={successTone(d?.success_rate ?? null)} hint={`${formatNumber(d?.attempts)} attempts`} />
            <KpiCard loading={s.isLoading} label="Latency p50 / p95" value={d ? `${formatDuration(d.latency_ms.p50)} / ${formatDuration(d.latency_ms.p95)}` : "—"} hint={d ? `p99 ${formatDuration(d.latency_ms.p99)}` : undefined} />
            <KpiCard loading={s.isLoading} label="Pending / in flight" value={d ? `${formatNumber(d.tasks.pending)} / ${formatNumber(d.tasks.in_flight)}` : "—"} hint="Right now" />
            <KpiCard loading={s.isLoading} label="Dead-lettered" value={formatNumber(d?.tasks.dead)} tone={d?.tasks.dead ? "failing" : "neutral"} hint="Replayable from the Replay tab" />
          </div>
          <Card>
            <CardHeader title="Success rate and latency" />
            <div className="p-4">
              {s.isLoading ? <Skeleton className="h-54 w-full" /> : d && d.series.length > 0 ? <LazySuccessLatencyCharts series={d.series} /> : <EmptyState title="No attempts in this window." />}
            </div>
          </Card>
          <Card>
            <CardHeader title="Breaker and status timeline" description="State changes recorded in the audit log" />
            {s.isLoading ? (
              <Skeleton className="m-4 h-20" />
            ) : d?.events && d.events.length > 0 ? (
              <ol className="divide-y divide-line">
                {d.events.map((ev, i) => (
                  <li key={i} className="flex items-center justify-between gap-4 px-4 py-2.5 text-sm">
                    <span>{eventLabel(ev.action)}</span>
                    <time className="font-mono text-xs text-fg-subtle" dateTime={ev.created_at}>
                      {formatDateTime(ev.created_at)}
                    </time>
                  </li>
                ))}
              </ol>
            ) : (
              <EmptyState icon={History} title="No breaker or status changes in this window." />
            )}
          </Card>
        </>
      )}
    </div>
  );
}

function eventLabel(a: string) {
  return (
    {
      "breaker.opened": "Breaker opened: deliveries deferred",
      "breaker.reopened": "Probe failed: breaker re-opened with longer cool-off",
      "breaker.closed": "Probe succeeded: breaker closed",
      "endpoint.auto_disabled": "Auto-disabled after failing continuously",
      "endpoint.disabled_gone": "Disabled: endpoint returned 410 Gone",
      "endpoint.paused": "Paused by an operator",
      "endpoint.resumed": "Resumed by an operator",
    }[a] ?? a
  );
}

