"use client";
// System topology: a 2D architecture view (ADR-0010 explains why not 3D). Every status on
// it comes from the API: /readyz for PostgreSQL and Redis, /v1/overview for delivery health.
// Components the console cannot observe directly (workers, janitor) are shown as such.
import * as React from "react";
import { PageHeader } from "@/components/common";
import { ErrorState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Card, CardHeader, Skeleton } from "@/components/ui/primitives";
import { useOverview, useReadiness } from "@/lib/api/hooks";
import { cn } from "@/lib/cn";
import { formatDuration, formatNumber, formatPercent } from "@/lib/format";
import type { StatusInfo } from "@/lib/status";

interface NodeDef {
  id: string;
  label: string;
  x: number;
  y: number;
  status: StatusInfo;
  detail: string;
}

const ok: StatusInfo = { tone: "success", label: "Healthy", icon: "check" };
const bad: StatusInfo = { tone: "failing", label: "Unavailable", icon: "x" };
const degraded: StatusInfo = { tone: "retrying", label: "Degraded", icon: "refresh" };
const unknown: StatusInfo = { tone: "neutral", label: "Not observed", icon: "dot" };

export function SystemView() {
  const ready = useReadiness();
  const ov = useOverview();
  const [sel, setSel] = React.useState<string>("api");
  if (ready.isError) return <ErrorState error={ready.error} onRetry={() => ready.refetch()} />;
  const r = ready.data;
  const o = ov.data;
  const redis = r?.checks.redis;
  const nodes: NodeDef[] = [
    { id: "api", label: "api", x: 120, y: 70, status: r ? ok : unknown, detail: "Accepts events, writes message + tasks in one transaction, serves this console." },
    { id: "pg", label: "PostgreSQL", x: 360, y: 70, status: !r ? unknown : r.checks.postgres === "ok" ? ok : bad, detail: "Source of truth and work queue (SKIP LOCKED claims, leases)." },
    {
      id: "redis",
      label: "Redis",
      x: 360,
      y: 210,
      status: !redis ? unknown : redis === "ok" ? ok : redis === "degraded" ? degraded : { tone: "neutral", label: "Not configured", icon: "dot" },
      detail: "Token buckets and shared breaker state. Losing it degrades to local limits; no data is lost.",
    },
    {
      id: "workers",
      label: "workers",
      x: 600,
      y: 70,
      status: o ? (o.current.attempts > 0 ? ok : unknown) : unknown,
      detail: o?.current.attempts ? `${formatNumber(o.current.attempts)} attempts in 24 h — workers are delivering.` : "No attempts in 24 h, so worker activity cannot be confirmed.",
    },
    { id: "janitor", label: "janitor", x: 600, y: 210, status: unknown, detail: "Lease recovery, auto-disable, replays, partitions. Observed via Prometheus, not the API." },
    {
      id: "endpoints",
      label: "customer endpoints",
      x: 840,
      y: 140,
      status: !o ? unknown : o.needs_attention.some((a) => a.status === "disabled" || a.failing_since) ? degraded : ok,
      detail: o ? `Success ${formatPercent(o.current.success_rate)}, lag p95 ${formatDuration(o.current.lag_p95_ms)}, ${o.needs_attention.length} need attention.` : "",
    },
  ];
  const edges: [string, string, string][] = [
    ["api", "pg", "one tx: message + tasks"],
    ["workers", "pg", "claim / record"],
    ["api", "redis", "API key limits"],
    ["workers", "redis", "bucket, breaker"],
    ["janitor", "pg", "recover, retain"],
    ["workers", "endpoints", "signed POST"],
  ];
  const at = (id: string) => nodes.find((n) => n.id === id)!;
  const selected = at(sel);
  const stroke = { success: "var(--color-success)", retrying: "var(--color-retrying)", failing: "var(--color-failing)", disabled: "var(--color-disabled)", paused: "var(--color-paused)", neutral: "var(--color-line-strong)" };
  return (
    <>
      <PageHeader title="System" description="Live component health. Statuses come from /readyz and delivery data; nothing here is simulated." />
      <div className="grid gap-4 xl:grid-cols-3">
        <Card className="min-w-0 xl:col-span-2">
          <CardHeader title="Topology" description="Select a component (or Tab to it) for details" />
          <div className="overflow-x-auto p-4">
            {!r ? (
              <Skeleton className="h-64 w-full" />
            ) : (
              <svg viewBox="0 0 960 280" className="min-w-160 w-full" role="group" aria-label="Hookline architecture">
                {edges.map(([a, b, label]) => {
                  const A = at(a), B = at(b);
                  return (
                    <g key={a + b} aria-hidden>
                      <line x1={A.x} y1={A.y} x2={B.x} y2={B.y} stroke="var(--color-line-strong)" strokeWidth={1.5} strokeDasharray={a === "janitor" ? "4 4" : undefined} />
                      <text x={(A.x + B.x) / 2} y={(A.y + B.y) / 2 - 6} textAnchor="middle" fontSize={11} fill="var(--color-fg-subtle)">
                        {label}
                      </text>
                    </g>
                  );
                })}
                {nodes.map((n) => (
                  <g
                    key={n.id}
                    tabIndex={0}
                    role="button"
                    aria-pressed={sel === n.id}
                    aria-label={`${n.label}: ${n.status.label}`}
                    onClick={() => setSel(n.id)}
                    onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), setSel(n.id))}
                    className="cursor-pointer outline-none [&:focus-visible>rect]:stroke-[var(--color-focus)]"
                  >
                    <rect x={n.x - 70} y={n.y - 26} width={140} height={52} rx={8} fill="var(--color-surface-2)" stroke={sel === n.id ? "var(--color-accent)" : stroke[n.status.tone]} strokeWidth={sel === n.id ? 2 : 1.5} />
                    <circle cx={n.x - 52} cy={n.y} r={5} fill={stroke[n.status.tone]} />
                    <text x={n.x - 40} y={n.y - 3} fontSize={13} fontWeight={600} fill="var(--color-fg)">
                      {n.label}
                    </text>
                    <text x={n.x - 40} y={n.y + 13} fontSize={11} fill="var(--color-fg-subtle)">
                      {n.status.label}
                    </text>
                  </g>
                ))}
              </svg>
            )}
          </div>
        </Card>
        <Card className="min-w-0">
          <CardHeader title={selected.label} />
          <div className="flex flex-col gap-3 p-4">
            <StatusBadge info={selected.status} className="self-start" />
            <p className="text-sm text-fg-muted">{selected.detail}</p>
          </div>
          <ul className="divide-y divide-line border-t border-line" aria-label="All components">
            {nodes.map((n) => (
              <li key={n.id}>
                <button type="button" onClick={() => setSel(n.id)} className={cn("flex w-full items-center justify-between px-4 py-2.5 text-left text-sm transition-state hover:bg-surface-2", sel === n.id && "bg-surface-2")}>
                  {n.label}
                  <StatusBadge info={n.status} />
                </button>
              </li>
            ))}
          </ul>
        </Card>
      </div>
    </>
  );
}
