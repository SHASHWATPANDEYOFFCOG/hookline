import { Ban, Check, CircleDot, Clock, Pause, RefreshCw, ShieldAlert, X, Zap, type LucideIcon } from "lucide-react";
import { cn } from "@/lib/cn";
import type { IconName, StatusInfo, Tone } from "@/lib/status";

const icons: Record<IconName, LucideIcon> = {
  check: Check,
  refresh: RefreshCw,
  x: X,
  ban: Ban,
  pause: Pause,
  clock: Clock,
  zap: Zap,
  shield: ShieldAlert,
  dot: CircleDot,
};

export const toneClass: Record<Tone, string> = {
  success: "text-success bg-success-soft border-success/25",
  retrying: "text-retrying bg-retrying-soft border-retrying/25",
  failing: "text-failing bg-failing-soft border-failing/25",
  disabled: "text-disabled bg-disabled-soft border-disabled/25",
  paused: "text-paused bg-paused-soft border-paused/25",
  neutral: "text-fg-muted bg-surface-2 border-line",
};

export const toneText: Record<Tone, string> = {
  success: "text-success",
  retrying: "text-retrying",
  failing: "text-failing",
  disabled: "text-disabled",
  paused: "text-paused",
  neutral: "text-fg-muted",
};

/** StatusBadge: icon + label + colour. Colour alone never carries meaning. */
export function StatusBadge({ info, className, compact }: { info: StatusInfo; className?: string; compact?: boolean }) {
  const Icon = icons[info.icon];
  return (
    <span
      className={cn(
        "inline-flex h-6 items-center gap-1.5 whitespace-nowrap rounded-sm border px-2 text-xs font-medium",
        toneClass[info.tone],
        className,
      )}
      data-tone={info.tone}
    >
      <Icon size={12} strokeWidth={2} aria-hidden />
      {compact ? <span className="sr-only">{info.label}</span> : info.label}
    </span>
  );
}

export function StatusIcon({ info, size = 14 }: { info: StatusInfo; size?: number }) {
  const Icon = icons[info.icon];
  return <Icon size={size} strokeWidth={2} className={toneText[info.tone]} aria-label={info.label} role="img" />;
}
