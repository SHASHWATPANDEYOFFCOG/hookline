"use client";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { api, qs } from "./client";
import type {
  Analytics,
  ApiKey,
  Incident,
  App,
  Attempt,
  AuditEntry,
  Endpoint,
  EndpointStats,
  EventType,
  Me,
  Member,
  Message,
  MessageDetail,
  Overview,
  Page,
  Readiness,
  ReplayJob,
} from "./types";

export const LIVE = 10_000; // live views refresh every 10 s (spec)

export const useMe = () => useQuery({ queryKey: ["me"], queryFn: () => api<Me>("/v1/me") });
export const useOverview = () => useQuery({ queryKey: ["overview"], queryFn: () => api<Overview>("/v1/overview"), refetchInterval: LIVE });
export const useReadiness = () =>
  useQuery({
    queryKey: ["readyz"],
    queryFn: async () => {
      const r = await fetch("/readyz");
      return (await r.json()) as Readiness;
    },
    refetchInterval: LIVE,
  });

export const useApps = (search?: string) =>
  useInfiniteQuery({
    queryKey: ["apps", search ?? ""],
    queryFn: ({ pageParam }) => api<Page<App>>(`/v1/apps${qs({ cursor: pageParam, search, limit: 50 })}`),
    initialPageParam: "" as string,
    getNextPageParam: (p) => p.next_cursor || undefined,
    refetchInterval: LIVE,
  });

export const useApp = (id: string) => useQuery({ queryKey: ["app", id], queryFn: () => api<App>(`/v1/apps/${id}`) });
export const useEndpoints = (appId: string) =>
  useQuery({ queryKey: ["endpoints", appId], queryFn: () => api<Page<Endpoint>>(`/v1/apps/${appId}/endpoints`), refetchInterval: LIVE });
export const useEndpoint = (appId: string, epId: string) =>
  useQuery({ queryKey: ["endpoint", epId], queryFn: () => api<Endpoint>(`/v1/apps/${appId}/endpoints/${epId}`), refetchInterval: LIVE });
export const useEndpointStats = (appId: string, epId: string, window: string) =>
  useQuery({
    queryKey: ["endpoint-stats", epId, window],
    queryFn: () => api<EndpointStats>(`/v1/apps/${appId}/endpoints/${epId}/stats${qs({ window })}`),
    refetchInterval: LIVE,
  });

export const useEventTypes = () => useQuery({ queryKey: ["event-types"], queryFn: () => api<Page<EventType>>("/v1/event-types") });

export interface MessageFilters {
  app_id?: string;
  event_type?: string;
  /** sliding window: only messages newer than now - range_ms (computed at fetch time) */
  range_ms?: number | null;
}

export const useMessages = (f: MessageFilters) =>
  useInfiniteQuery({
    queryKey: ["messages", f],
    queryFn: ({ pageParam }) => {
      const after = f.range_ms ? new Date(Date.now() - f.range_ms).toISOString() : undefined;
      return api<Page<Message>>(`/v1/messages${qs({ app_id: f.app_id, event_type: f.event_type, after, cursor: pageParam, limit: 50 })}`);
    },
    initialPageParam: "" as string,
    getNextPageParam: (p) => p.next_cursor || undefined,
    refetchInterval: LIVE,
  });

export const useMessage = (id: string) =>
  useQuery({ queryKey: ["message", id], queryFn: () => api<MessageDetail>(`/v1/messages/${id}`), refetchInterval: LIVE });
export const useMessageAttempts = (id: string) =>
  useQuery({ queryKey: ["message-attempts", id], queryFn: () => api<Page<Attempt>>(`/v1/messages/${id}/attempts`), refetchInterval: LIVE });

export const useEndpointAttempts = (epId: string, outcome?: string) =>
  useInfiniteQuery({
    queryKey: ["endpoint-attempts", epId, outcome ?? ""],
    queryFn: ({ pageParam }) => api<Page<Attempt>>(`/v1/endpoints/${epId}/attempts${qs({ outcome, cursor: pageParam, limit: 100 })}`),
    initialPageParam: "" as string,
    getNextPageParam: (p) => p.next_cursor || undefined,
    refetchInterval: LIVE,
  });

export const useReplayJob = (id: string | null) =>
  useQuery({
    queryKey: ["replay-job", id],
    queryFn: () => api<ReplayJob>(`/v1/replay-jobs/${id}`),
    enabled: !!id,
    refetchInterval: (q) => (q.state.data && ["completed", "failed"].includes(q.state.data.state) ? false : 1000),
  });

export const useAnalytics = (window: string) =>
  useQuery({ queryKey: ["analytics", window], queryFn: () => api<Analytics>(`/v1/analytics${qs({ window })}`), refetchInterval: LIVE });
export const useIncidents = () =>
  useInfiniteQuery({
    queryKey: ["incidents"],
    queryFn: ({ pageParam }) => api<Page<Incident>>(`/v1/incidents${qs({ cursor: pageParam, limit: 50 })}`),
    initialPageParam: "" as string,
    getNextPageParam: (p) => p.next_cursor || undefined,
    refetchInterval: LIVE,
  });

export const useApiKeys = () => useQuery({ queryKey: ["api-keys"], queryFn: () => api<Page<ApiKey>>("/v1/api-keys") });
export const useMembers = () => useQuery({ queryKey: ["members"], queryFn: () => api<Page<Member>>("/v1/members") });
export const useAudit = () =>
  useInfiniteQuery({
    queryKey: ["audit"],
    queryFn: ({ pageParam }) => api<Page<AuditEntry>>(`/v1/audit-log${qs({ cursor: pageParam, limit: 100 })}`),
    initialPageParam: "" as string,
    getNextPageParam: (p) => p.next_cursor || undefined,
  });

/** useApiMutation runs a request and invalidates the listed query keys on success. */
export function useApiMutation<TVars, TRes = unknown>(fn: (v: TVars) => Promise<TRes>, invalidate: QueryKey[] = []) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => Promise.all(invalidate.map((k) => qc.invalidateQueries({ queryKey: k }))),
  });
}
