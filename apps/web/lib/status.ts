// One place that maps every backend state to a fixed status meaning (tone), label and icon.
// Colour is never the only signal: StatusBadge always shows the icon and the label.
import type { BreakerState, EndpointStatus, Outcome, TaskStatus } from "./api/types";

export type Tone = "success" | "retrying" | "failing" | "disabled" | "paused" | "neutral";
export type IconName = "check" | "refresh" | "x" | "ban" | "pause" | "clock" | "zap" | "shield" | "dot";

export interface StatusInfo {
  tone: Tone;
  label: string;
  icon: IconName;
}

const endpoint: Record<EndpointStatus, StatusInfo> = {
  active: { tone: "success", label: "Active", icon: "check" },
  paused: { tone: "paused", label: "Paused", icon: "pause" },
  disabled: { tone: "disabled", label: "Disabled", icon: "ban" },
};

const breaker: Record<BreakerState, StatusInfo> = {
  closed: { tone: "success", label: "Closed", icon: "check" },
  half_open: { tone: "retrying", label: "Half-open", icon: "refresh" },
  open: { tone: "failing", label: "Open", icon: "zap" },
  unknown: { tone: "neutral", label: "Unknown", icon: "dot" },
};

const task: Record<TaskStatus, StatusInfo> = {
  pending: { tone: "retrying", label: "Pending", icon: "clock" },
  in_flight: { tone: "retrying", label: "In flight", icon: "refresh" },
  succeeded: { tone: "success", label: "Succeeded", icon: "check" },
  dead: { tone: "failing", label: "Dead", icon: "x" },
  cancelled: { tone: "disabled", label: "Cancelled", icon: "ban" },
};

const outcome: Record<Outcome, StatusInfo> = {
  success: { tone: "success", label: "Success", icon: "check" },
  http_4xx: { tone: "failing", label: "HTTP 4xx", icon: "x" },
  http_5xx: { tone: "failing", label: "HTTP 5xx", icon: "x" },
  timeout: { tone: "failing", label: "Timeout", icon: "clock" },
  connection_error: { tone: "failing", label: "Connection error", icon: "x" },
  dns_error: { tone: "failing", label: "DNS error", icon: "x" },
  tls_error: { tone: "failing", label: "TLS error", icon: "x" },
  ssrf_blocked: { tone: "disabled", label: "SSRF blocked", icon: "shield" },
};

const unknown: StatusInfo = { tone: "neutral", label: "Unknown", icon: "dot" };

export function endpointStatus(s: string): StatusInfo {
  return endpoint[s as EndpointStatus] ?? unknown;
}
export function breakerStatus(s: string): StatusInfo {
  return breaker[s as BreakerState] ?? unknown;
}
export function taskStatus(s: string): StatusInfo {
  return task[s as TaskStatus] ?? unknown;
}
export function outcomeStatus(s: string): StatusInfo {
  return outcome[s as Outcome] ?? unknown;
}

/** A pending task that has already failed at least once is "retrying", not just queued. */
export function taskDisplay(status: TaskStatus, attempts: number): StatusInfo {
  if (status === "pending" && attempts > 0) return { tone: "retrying", label: "Retrying", icon: "refresh" };
  return taskStatus(status);
}

/** successTone grades a success rate for KPI emphasis. */
export function successTone(rate: number | null): Tone {
  if (rate === null) return "neutral";
  if (rate >= 0.99) return "success";
  if (rate >= 0.9) return "retrying";
  return "failing";
}

export const outcomeOrder: Outcome[] = [
  "success",
  "http_4xx",
  "http_5xx",
  "timeout",
  "connection_error",
  "dns_error",
  "tls_error",
  "ssrf_blocked",
];
