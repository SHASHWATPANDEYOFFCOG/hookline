"use client";
// Charts: Recharts with token colours, a visually hidden text summary for screen readers,
// and a "view as table" toggle (spec accessibility rule).
import * as React from "react";
import { Area, AreaChart, Bar, BarChart, CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { Outcome } from "@/lib/api/types";
import { formatDuration, formatNumber, formatPercent } from "@/lib/format";
import { outcomeOrder, outcomeStatus } from "@/lib/status";
import { tokens } from "@/lib/tokens";
import { Button } from "./ui/primitives";

const outcomeColor: Record<Outcome, string> = {
  success: tokens.status.success,
  http_4xx: tokens.status.retrying,
  http_5xx: tokens.status.failing,
  timeout: tokens.status.failing,
  connection_error: tokens.status.failing,
  dns_error: tokens.status.failing,
  tls_error: tokens.status.failing,
  ssrf_blocked: tokens.status.disabled,
};

const axis = { stroke: tokens.color.fgSubtle, fontSize: 11, tickLine: false, axisLine: false } as const;
const hour = (iso: string) => new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });

function ChartFrame({ summary, table, children, height = 220 }: { summary: string; table: React.ReactNode; children: React.ReactElement; height?: number }) {
  const [asTable, setAsTable] = React.useState(false);
  return (
    <figure className="flex flex-col gap-2">
      <figcaption className="sr-only">{summary}</figcaption>
      <div className="flex justify-end">
        <Button size="sm" variant="ghost" onClick={() => setAsTable(!asTable)} aria-pressed={asTable}>
          {asTable ? "View as chart" : "View as table"}
        </Button>
      </div>
      {asTable ? (
        <div className="max-h-72 overflow-auto">{table}</div>
      ) : (
        <div style={{ height }} aria-hidden>
          <ResponsiveContainer width="100%" height="100%">
            {children}
          </ResponsiveContainer>
        </div>
      )}
    </figure>
  );
}

function SimpleTable({ head, rows }: { head: string[]; rows: (string | number)[][] }) {
  return (
    <table className="w-full text-sm">
      <thead>
        <tr className="border-b border-line text-left text-xs text-fg-subtle">
          {head.map((h) => (
            <th key={h} scope="col" className="px-2 py-1.5 font-medium">
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => (
          <tr key={i} className="border-b border-line last:border-0">
            {r.map((c, j) => (
              <td key={j} className="tabular px-2 py-1.5">
                {c}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

const tooltipStyle = { background: "var(--color-surface-3)", border: "1px solid var(--color-line)", borderRadius: 6, fontSize: 12, color: "var(--color-fg)" };

export function OutcomeChart({ series }: { series: { bucket: string; outcome: Outcome; count: number }[] }) {
  const buckets = new Map<string, Record<string, number | string>>();
  for (const p of series) {
    const row = buckets.get(p.bucket) ?? { bucket: p.bucket };
    row[p.outcome] = p.count;
    buckets.set(p.bucket, row);
  }
  const data = [...buckets.values()];
  const present = outcomeOrder.filter((o) => series.some((s) => s.outcome === o));
  const totals = Object.fromEntries(present.map((o) => [o, series.filter((s) => s.outcome === o).reduce((a, b) => a + b.count, 0)]));
  const summary = `Attempts by outcome over the last 24 hours: ${present.map((o) => `${outcomeStatus(o).label} ${totals[o]}`).join(", ")}.`;
  return (
    <ChartFrame
      summary={summary}
      table={<SimpleTable head={["Hour", ...present.map((o) => outcomeStatus(o).label)]} rows={data.map((d) => [hour(d.bucket as string), ...present.map((o) => (d[o] as number) ?? 0)])} />}
    >
      <BarChart accessibilityLayer={false} data={data} margin={{ top: 4, right: 4, left: -16, bottom: 0 }}>
        <CartesianGrid stroke={tokens.color.line} vertical={false} />
        <XAxis dataKey="bucket" tickFormatter={hour} {...axis} minTickGap={24} />
        <YAxis allowDecimals={false} {...axis} />
        <Tooltip contentStyle={tooltipStyle} labelFormatter={(l) => hour(String(l))} cursor={{ fill: "var(--color-surface-2)" }} />
        {present.map((o) => (
          <Bar key={o} dataKey={o} name={outcomeStatus(o).label} stackId="a" fill={outcomeColor[o]} isAnimationActive={false} />
        ))}
      </BarChart>
    </ChartFrame>
  );
}

export function SuccessLatencyCharts({ series }: { series: { bucket: string; attempts: number; successes: number; p95_ms: number }[] }) {
  const data = series.map((s) => ({ ...s, rate: s.attempts ? s.successes / s.attempts : null }));
  const table = (
    <SimpleTable
      head={["Bucket", "Attempts", "Success rate", "p95 latency"]}
      rows={data.map((d) => [hour(d.bucket), formatNumber(d.attempts), formatPercent(d.rate), formatDuration(d.p95_ms)])}
    />
  );
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <ChartFrame summary={`Success rate per bucket for ${data.length} buckets.`} table={table} height={180}>
        <AreaChart accessibilityLayer={false} data={data} margin={{ top: 4, right: 4, left: -16, bottom: 0 }}>
          <CartesianGrid stroke={tokens.color.line} vertical={false} />
          <XAxis dataKey="bucket" tickFormatter={hour} {...axis} minTickGap={24} />
          <YAxis domain={[0, 1]} tickFormatter={(v) => `${Math.round(v * 100)}%`} {...axis} />
          <Tooltip contentStyle={tooltipStyle} labelFormatter={(l) => hour(String(l))} formatter={(v) => formatPercent(Number(v))} />
          <Area dataKey="rate" name="Success rate" stroke={tokens.status.success} fill={tokens.status.success} fillOpacity={0.12} isAnimationActive={false} connectNulls />
        </AreaChart>
      </ChartFrame>
      <ChartFrame summary={`p95 latency per bucket for ${data.length} buckets.`} table={table} height={180}>
        <LineChart accessibilityLayer={false} data={data} margin={{ top: 4, right: 4, left: -8, bottom: 0 }}>
          <CartesianGrid stroke={tokens.color.line} vertical={false} />
          <XAxis dataKey="bucket" tickFormatter={hour} {...axis} minTickGap={24} />
          <YAxis tickFormatter={(v) => formatDuration(v)} {...axis} />
          <Tooltip contentStyle={tooltipStyle} labelFormatter={(l) => hour(String(l))} formatter={(v) => formatDuration(Number(v))} />
          <Line dataKey="p95_ms" name="p95 latency" stroke={tokens.color.accent} dot={false} strokeWidth={1.75} isAnimationActive={false} />
        </LineChart>
      </ChartFrame>
    </div>
  );
}

/** Sparkline: tiny inline success-rate trend (decorative; the number is shown next to it). */
export function Sparkline({ values, label }: { values: number[]; label: string }) {
  if (values.length < 2) return <span className="text-xs text-fg-subtle">—</span>;
  const w = 80;
  const h = 20;
  const max = Math.max(...values, 1);
  const pts = values.map((v, i) => `${(i / (values.length - 1)) * w},${h - (v / max) * h}`).join(" ");
  return (
    <svg width={w} height={h} role="img" aria-label={label} className="text-accent">
      <polyline points={pts} fill="none" stroke="currentColor" strokeWidth={1.5} />
    </svg>
  );
}
