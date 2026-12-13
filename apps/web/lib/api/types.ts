// Types mirror docs/api/openapi.yaml (the contract is enforced server-side by kin-openapi
// contract tests). Keep in sync when the spec changes.

export type Role = "owner" | "admin" | "developer" | "viewer";
export type EndpointStatus = "active" | "paused" | "disabled";
export type BreakerState = "closed" | "open" | "half_open" | "unknown";
export type TaskStatus = "pending" | "in_flight" | "succeeded" | "dead" | "cancelled";
export type Outcome =
  | "success"
  | "http_4xx"
  | "http_5xx"
  | "timeout"
  | "connection_error"
  | "dns_error"
  | "tls_error"
  | "ssrf_blocked";

export interface Problem {
  type: string;
  title: string;
  status: number;
  detail?: string;
  instance?: string;
  request_id?: string;
  errors?: Record<string, string>;
}

export interface Page<T> {
  data: T[];
  next_cursor?: string;
}

export interface User {
  id: string;
  email: string;
}
export interface TenantRef {
  id: string;
  name: string;
  role: Role;
}
export interface Session {
  access_token: string;
  expires_at: string;
  user: User;
  tenant: TenantRef;
}
export interface Me {
  user: User;
  tenant_id: string;
  role: Role;
  tenants: TenantRef[];
}

export interface ApiKey {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  last_used_at: string | null;
  revoked_at: string | null;
  created_at: string;
  key?: string;
}
export interface Member {
  user_id: string;
  email: string;
  role: Role;
  created_at: string;
}
export interface EventType {
  id: string;
  name: string;
  description: string | null;
  archived_at: string | null;
  created_at: string;
}
export interface App {
  id: string;
  name: string;
  external_uid: string | null;
  created_at: string;
  endpoint_count?: number;
  attempts_24h?: number;
  success_rate_24h: number | null;
  last_message_at: string | null;
}
export interface Endpoint {
  id: string;
  application_id: string;
  url: string;
  description: string | null;
  event_type_filter: string[] | null;
  rate_limit_per_sec: number;
  status: EndpointStatus;
  disabled_reason: string | null;
  failing_since: string | null;
  breaker_state: BreakerState;
  created_at: string;
  updated_at: string;
}
export interface PublishResult {
  id: string;
  event_type: string;
  tasks_created: number;
  created_at: string;
}
export interface Message {
  id: string;
  application_id: string;
  event_type: string;
  created_at: string;
}
export interface Task {
  id: string;
  endpoint_id: string;
  endpoint_url: string;
  endpoint_status: EndpointStatus;
  status: TaskStatus;
  attempt_count: number;
  next_attempt_at: string;
  last_outcome: Outcome | null;
  last_status_code: number | null;
  replay_of: string | null;
  created_at: string;
  updated_at: string;
}
export interface MessageDetail extends Message {
  payload: unknown;
  webhook_id: string;
  tasks: Task[];
}
export interface Attempt {
  id: string;
  task_id: string;
  endpoint_id: string;
  message_id?: string;
  attempt_no: number;
  started_at: string;
  duration_ms: number | null;
  outcome: Outcome;
  status_code: number | null;
  response_snippet: string | null;
  error_detail: string | null;
  request_headers: Record<string, string> | null;
}
export interface ReplayJob {
  id: string;
  endpoint_id: string;
  since: string;
  until: string;
  statuses: TaskStatus[];
  state: "queued" | "running" | "completed" | "failed";
  tasks_created: number;
  error: string | null;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
}
export interface AuditEntry {
  id: string;
  actor_type: "user" | "api_key" | "system";
  actor_id: string | null;
  actor_email: string | null;
  action: string;
  target_type: string | null;
  target_id: string | null;
  metadata: Record<string, unknown>;
  created_at: string;
}
export interface Period {
  messages: number;
  attempts: number;
  successes: number;
  success_rate: number | null;
  lag_p95_ms: number | null;
}
export interface Overview {
  window: string;
  current: Period;
  previous: Period;
  pending_tasks: number;
  open_breakers: number | null;
  generated_at: string;
  outcome_series: { bucket: string; outcome: Outcome; count: number }[];
  needs_attention: {
    endpoint_id: string;
    application_id: string;
    application_name: string;
    url: string;
    status: EndpointStatus;
    reason: string | null;
    failing_since: string | null;
  }[];
}
export interface EndpointStats {
  window: "1h" | "24h" | "7d";
  attempts: number;
  successes: number;
  success_rate: number | null;
  latency_ms: { p50: number; p95: number; p99: number };
  breaker_state: BreakerState;
  tasks: { pending: number; in_flight: number; dead: number };
  series: { bucket: string; attempts: number; successes: number; p95_ms: number }[];
  events: { action: string; created_at: string }[] | null;
}
export interface Readiness {
  status: "ready" | "not_ready";
  checks: { postgres: "ok" | "unavailable"; redis: "ok" | "degraded" | "not_configured" };
}
export interface EndpointHealth {
  endpoint_id: string;
  application_id: string;
  application_name: string;
  url: string;
  status: EndpointStatus;
  attempts: number;
  successes: number;
  success_rate: number | null;
  p95_ms: number;
  dead: number;
}
export interface Analytics {
  window: "24h" | "7d";
  attempts: number;
  successes: number;
  success_rate: number | null;
  latency_ms: { p50: number; p95: number; p99: number };
  outcome_series: { bucket: string; outcome: Outcome; count: number }[];
  endpoints: EndpointHealth[];
}
export interface Incident {
  id: string;
  action: "breaker.opened" | "breaker.reopened" | "breaker.closed" | "endpoint.failing" | "endpoint.auto_disabled" | "endpoint.disabled_gone";
  endpoint_id: string | null;
  endpoint_url: string | null;
  application_id: string | null;
  metadata: Record<string, unknown>;
  created_at: string;
}
