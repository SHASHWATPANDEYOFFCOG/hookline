import { ArrowDownRight, ArrowUpRight, Minus } from "lucide-react";
import { cn } from "@/lib/cn";
import type { Tone } from "@/lib/status";
import { toneText } from "./status-badge";
import { Skeleton } from "./ui/primitives";

export interface KpiCardProps {
  label: string;
  value: string;
  unit?: string;
  /** relative change vs previous period (0.12 = +12%); null = no baseline */
  delta?: number | null;
  /** whether an increase is good (success rate) or bad (lag) */
  higherIsBetter?: boolean;
  tone?: Tone;
  hint?: string;
  loading?: boolean;
}

export function KpiCard({ label, value, unit, delta, higherIsBetter = true, tone = "neutral", hint, loading }: KpiCardProps) {
  const good = delta == null || delta === 0 ? null : delta > 0 === higherIsBetter;
  const DeltaIcon = delta == null || delta === 0 ? Minus : delta > 0 ? ArrowUpRight : ArrowDownRight;
  return (
    <section className="flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-surface px-4 py-3" aria-label={label}>
      <h3 className="truncate text-xs font-medium uppercase tracking-wide text-fg-subtle">{label}</h3>
      {loading ? (
        <Skeleton className="h-8 w-24" />
      ) : (
        <p className="flex items-baseline gap-1">
          <span key={value} className={cn("tabular text-xl font-semibold animate-enter", tone === "neutral" ? "text-fg" : toneText[tone])}>
            {value}
          </span>
          {unit && <span className="text-sm text-fg-subtle">{unit}</span>}
        </p>
      )}
      <p className="flex items-center gap-1 text-xs text-fg-subtle">
        {loading ? (
          <Skeleton className="h-4 w-28" />
        ) : delta === undefined ? (
          (hint ?? " ")
        ) : (
          <>
            <DeltaIcon size={12} strokeWidth={2} aria-hidden className={good === null ? "" : good ? "text-success" : "text-failing"} />
            <span className="tabular">{delta == null ? "no previous data" : `${delta > 0 ? "+" : ""}${(delta * 100).toFixed(1)}% vs previous 24 h`}</span>
          </>
        )}
      </p>
    </section>
  );
}
