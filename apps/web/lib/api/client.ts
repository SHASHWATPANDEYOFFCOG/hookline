// Minimal API client. The access token lives in memory only (never localStorage, so XSS
// cannot read a long-lived credential); the refresh token is an HttpOnly cookie the
// browser sends to /v1/auth/refresh. A 401 triggers one refresh, then the call is retried.
import type { Problem, Session } from "./types";

export class ApiError extends Error {
  readonly status: number;
  readonly problem: Problem;
  constructor(problem: Problem) {
    super(problem.detail || problem.title);
    this.status = problem.status;
    this.problem = problem;
  }
}

type Listener = (s: Session | null) => void;

let session: Session | null = null;
const listeners = new Set<Listener>();
let refreshing: Promise<Session | null> | null = null;

export function getSession() {
  return session;
}

export function setSession(s: Session | null) {
  session = s;
  listeners.forEach((l) => l(s));
}

export function onSessionChange(l: Listener) {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
}

function readCookie(name: string): string {
  if (typeof document === "undefined") return "";
  const m = document.cookie.match(new RegExp("(?:^|; )" + name + "=([^;]*)"));
  return m ? decodeURIComponent(m[1]) : "";
}

async function toError(res: Response): Promise<ApiError> {
  let p: Problem;
  try {
    p = (await res.json()) as Problem;
  } catch {
    p = { type: "about:blank", title: res.statusText || "Request failed", status: res.status };
  }
  if (!p.status) p.status = res.status;
  return new ApiError(p);
}

/** refresh rotates the refresh cookie; concurrent callers share one in-flight refresh. */
export function refresh(): Promise<Session | null> {
  if (!refreshing) {
    refreshing = (async () => {
      const csrf = readCookie("hl_csrf");
      if (!csrf) {
        setSession(null);
        return null;
      }
      const res = await fetch("/v1/auth/refresh", { method: "POST", headers: { "X-CSRF-Token": csrf }, credentials: "same-origin" });
      if (!res.ok) {
        setSession(null);
        return null;
      }
      const s = (await res.json()) as Session;
      setSession(s);
      return s;
    })().finally(() => {
      refreshing = null;
    });
  }
  return refreshing;
}

export interface RequestOptions {
  method?: string;
  body?: unknown;
  headers?: Record<string, string>;
  signal?: AbortSignal;
}

export async function api<T>(path: string, opts: RequestOptions = {}, retried = false): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json", ...opts.headers };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  if (session) headers["Authorization"] = `Bearer ${session.access_token}`;
  const res = await fetch(path, {
    method: opts.method ?? "GET",
    headers,
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
    credentials: "same-origin",
    signal: opts.signal,
  });
  if (res.status === 401 && !retried && !path.startsWith("/v1/auth/")) {
    if (await refresh()) return api<T>(path, opts, true);
  }
  if (!res.ok) throw await toError(res);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export async function logout() {
  const csrf = readCookie("hl_csrf");
  try {
    await fetch("/v1/auth/logout", { method: "POST", headers: { "X-CSRF-Token": csrf }, credentials: "same-origin" });
  } finally {
    setSession(null);
  }
}

/** qs builds a query string, dropping empty values. */
export function qs(params: Record<string, string | number | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

/** download streams an authenticated GET to a file (used for exports). */
export async function download(path: string, fallbackName: string, retried = false): Promise<void> {
  const headers: Record<string, string> = {};
  if (session) headers["Authorization"] = `Bearer ${session.access_token}`;
  const res = await fetch(path, { headers, credentials: "same-origin" });
  if (res.status === 401 && !retried && (await refresh())) return download(path, fallbackName, true);
  if (!res.ok) throw await toError(res);
  const name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? fallbackName;
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
