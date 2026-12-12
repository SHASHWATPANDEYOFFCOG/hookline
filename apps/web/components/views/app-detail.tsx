"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { Plus, Webhook } from "lucide-react";
import { useParams, useRouter } from "next/navigation";
import * as React from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import type * as z from "zod/mini";
import { PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { EmptyState, ErrorState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, Dialog, DialogContent, FormField, ICON, Input, Skeleton } from "@/components/ui/primitives";
import { ApiError, api } from "@/lib/api/client";
import { useApiMutation, useApp, useEndpoints, useEventTypes, useMe } from "@/lib/api/hooks";
import type { Endpoint } from "@/lib/api/types";
import { formatRelative } from "@/lib/format";
import { endpointSchema, validateEndpointUrl } from "@/lib/schemas";
import { breakerStatus, endpointStatus } from "@/lib/status";
import { canWrite } from "@/lib/roles";

const columns: ColumnDef<Endpoint, unknown>[] = [
  { accessorKey: "url", header: "URL", cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}</span> },
  {
    accessorKey: "status",
    header: "Status",
    cell: ({ row }) => (
      <StatusBadge info={row.original.failing_since && row.original.status === "active" ? { tone: "failing", label: "Failing", icon: "x" } : endpointStatus(row.original.status)} />
    ),
  },
  { accessorKey: "breaker_state", header: "Breaker", cell: (c) => <StatusBadge info={breakerStatus(c.getValue() as string)} /> },
  {
    accessorKey: "event_type_filter",
    header: "Events",
    enableSorting: false,
    cell: (c) => {
      const f = c.getValue() as string[] | null;
      return <span className="text-xs text-fg-muted">{f ? f.join(", ") : "All events"}</span>;
    },
  },
  { accessorKey: "rate_limit_per_sec", header: "Rate limit", cell: (c) => <span className="tabular">{c.getValue() as number}/s</span> },
  { accessorKey: "created_at", header: "Created", cell: (c) => <span className="text-fg-muted">{formatRelative(c.getValue() as string)}</span> },
];

export function AppDetailView() {
  const { appId } = useParams<{ appId: string }>();
  const router = useRouter();
  const me = useMe();
  const app = useApp(appId);
  const eps = useEndpoints(appId);
  const [open, setOpen] = React.useState(false);
  const writable = canWrite(me.data?.role);
  if (app.isError) return <ErrorState error={app.error} onRetry={() => app.refetch()} />;
  return (
    <>
      <PageHeader
        crumbs={[{ href: "/apps", label: "Applications" }]}
        title={app.data ? app.data.name : <Skeleton className="h-6 w-48" />}
        description={app.data?.external_uid ? <span className="font-mono text-xs">external_uid: {app.data.external_uid}</span> : undefined}
        actions={
          writable && (
            <Button variant="primary" onClick={() => setOpen(true)}>
              <Plus {...ICON} aria-hidden /> Add endpoint
            </Button>
          )
        }
      />
      <Card>
        <DataTable
          caption="Endpoints"
          columns={columns}
          data={eps.data?.data}
          loading={eps.isLoading}
          error={eps.error}
          onRetry={() => eps.refetch()}
          getRowId={(e) => e.id}
          onRowClick={(e) => router.push(`/apps/${appId}/endpoints/${e.id}`)}
          rowLabel={(e) => `Open endpoint ${e.url}`}
          empty={
            <EmptyState
              icon={Webhook}
              title="No endpoints yet. Add the URL where this customer receives webhooks."
              action={
                writable ? (
                  <Button size="sm" variant="primary" onClick={() => setOpen(true)}>
                    <Plus {...ICON} aria-hidden /> Add endpoint
                  </Button>
                ) : undefined
              }
            />
          }
        />
      </Card>
      <EndpointSheet appId={appId} open={open} onOpenChange={setOpen} />
    </>
  );
}

type EndpointForm = z.input<typeof endpointSchema>;

export function EndpointSheet({ appId, open, onOpenChange, existing }: { appId: string; open: boolean; onOpenChange: (v: boolean) => void; existing?: Endpoint }) {
  const router = useRouter();
  const ets = useEventTypes();
  const allowHttp = typeof window !== "undefined" && (window.location.hostname === "localhost" || window.location.hostname === "127.0.0.1");
  const defaults: EndpointForm = existing
    ? { url: existing.url, description: existing.description ?? "", rate_limit_per_sec: existing.rate_limit_per_sec, event_type_filter: existing.event_type_filter ?? [] }
    : { url: "", description: "", rate_limit_per_sec: 20, event_type_filter: [] };
  const { register, handleSubmit, watch, setError, reset, formState } = useForm<EndpointForm>({ resolver: zodResolver(endpointSchema), defaultValues: defaults });
  React.useEffect(() => {
    if (open) reset(defaults);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const url = watch("url");
  const liveUrlError = url ? validateEndpointUrl(url, allowHttp) : null;
  const m = useApiMutation(
    (v: { url: string; description?: string; rate_limit_per_sec: number; event_type_filter: string[] }) =>
      existing
        ? api<Endpoint>(`/v1/apps/${appId}/endpoints/${existing.id}`, { method: "PATCH", body: v })
        : api<Endpoint>(`/v1/apps/${appId}/endpoints`, { method: "POST", body: v }),
    [["endpoints", appId], ["endpoint", existing?.id ?? ""]],
  );
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent side="right" title={existing ? "Edit endpoint" : "Add endpoint"} description="The URL is checked again at delivery time, so DNS changes cannot reach private networks.">
        <form
          className="flex flex-col gap-4"
          noValidate
          onSubmit={handleSubmit(async (raw) => {
            const v = endpointSchema.parse(raw);
            if (liveUrlError) return setError("url", { message: liveUrlError });
            try {
              const ep = await m.mutateAsync({ ...v, description: v.description || undefined });
              toast.success(existing ? "Endpoint updated" : "Endpoint created");
              onOpenChange(false);
              if (!existing) router.push(`/apps/${appId}/endpoints/${ep.id}`);
            } catch (e) {
              if (e instanceof ApiError && e.problem.errors) {
                for (const [k, msg] of Object.entries(e.problem.errors)) setError(k as keyof EndpointForm, { message: msg });
              } else if (e instanceof ApiError) toast.error(e.problem.detail ?? e.problem.title);
            }
          })}
        >
          <FormField id="ep-url" label="URL" error={formState.errors.url?.message ?? liveUrlError ?? undefined} hint="HTTPS on port 443. Redirects are never followed.">
            <Input autoFocus className="font-mono" placeholder="https://customer.example.com/webhooks" {...register("url")} />
          </FormField>
          <FormField id="ep-desc" label="Description (optional)" error={formState.errors.description?.message}>
            <Input {...register("description")} />
          </FormField>
          <FormField id="ep-rate" label="Rate limit (requests per second)" error={formState.errors.rate_limit_per_sec?.message} hint="Shared by all workers. 1-1000.">
            <Input type="number" min={1} max={1000} className="w-32 tabular" {...register("rate_limit_per_sec")} />
          </FormField>
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-medium">Event types</legend>
            <p className="text-xs text-fg-subtle">Leave all unchecked to receive every event type.</p>
            {ets.isLoading ? (
              <Skeleton className="h-16 w-full" />
            ) : (ets.data?.data ?? []).filter((e) => !e.archived_at).length === 0 ? (
              <p className="text-sm text-fg-muted">No event types defined yet.</p>
            ) : (
              <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                {(ets.data?.data ?? [])
                  .filter((e) => !e.archived_at)
                  .map((e) => (
                    <label key={e.id} className="flex items-center gap-2 text-sm">
                      <input type="checkbox" value={e.name} {...register("event_type_filter")} className="accent-[var(--color-accent)]" />
                      <span className="font-mono text-xs">{e.name}</span>
                    </label>
                  ))}
              </div>
            )}
          </fieldset>
          <div className="mt-2 flex justify-end gap-2">
            <Button onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              {existing ? "Save" : "Create endpoint"}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
