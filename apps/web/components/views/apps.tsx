"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { AppWindow, Plus, Search } from "lucide-react";
import { useRouter } from "next/navigation";
import * as React from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import type { z } from "zod";
import { PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { EmptyState } from "@/components/states";
import { Button, Card, Dialog, DialogContent, FormField, ICON, Input } from "@/components/ui/primitives";
import { ApiError, api } from "@/lib/api/client";
import { useApiMutation, useApps, useMe } from "@/lib/api/hooks";
import type { App } from "@/lib/api/types";
import { formatNumber, formatPercent, formatRelative } from "@/lib/format";
import { appSchema } from "@/lib/schemas";
import { successTone } from "@/lib/status";
import { toneText } from "@/components/status-badge";

export function canWrite(role?: string) {
  return role === "developer" || role === "admin" || role === "owner";
}

const columns: ColumnDef<App, unknown>[] = [
  { accessorKey: "name", header: "Name", cell: (c) => <span className="font-medium">{c.getValue() as string}</span> },
  { accessorKey: "endpoint_count", header: "Endpoints", cell: (c) => <span className="tabular">{formatNumber(c.getValue() as number)}</span> },
  {
    accessorKey: "success_rate_24h",
    header: "Success (24 h)",
    cell: (c) => {
      const v = c.getValue() as number | null;
      return <span className={`tabular ${toneText[successTone(v)]}`}>{formatPercent(v)}</span>;
    },
  },
  { accessorKey: "attempts_24h", header: "Attempts (24 h)", cell: (c) => <span className="tabular">{formatNumber(c.getValue() as number)}</span> },
  { accessorKey: "last_message_at", header: "Last activity", cell: (c) => <span className="text-fg-muted">{formatRelative(c.getValue() as string | null)}</span> },
  { accessorKey: "external_uid", header: "External UID", enableSorting: false, cell: (c) => <span className="font-mono text-xs text-fg-muted">{(c.getValue() as string) ?? "—"}</span> },
];

export function AppsView() {
  const router = useRouter();
  const me = useMe();
  const [search, setSearch] = React.useState("");
  const [debounced, setDebounced] = React.useState("");
  React.useEffect(() => {
    const t = setTimeout(() => setDebounced(search.trim()), 250);
    return () => clearTimeout(t);
  }, [search]);
  const q = useApps(debounced || undefined);
  const [open, setOpen] = React.useState(false);
  const writable = canWrite(me.data?.role);
  return (
    <>
      <PageHeader
        title="Applications"
        description="Each application groups the endpoints of one of your customers."
        actions={
          writable && (
            <Button variant="primary" onClick={() => setOpen(true)}>
              <Plus {...ICON} aria-hidden /> New application
            </Button>
          )
        }
      />
      <Card>
        <DataTable
          caption="Applications"
          columns={columns}
          data={q.data?.pages.flatMap((p) => p.data)}
          loading={q.isLoading}
          error={q.error}
          onRetry={() => q.refetch()}
          getRowId={(a) => a.id}
          onRowClick={(a) => router.push(`/apps/${a.id}`)}
          rowLabel={(a) => `Open application ${a.name}`}
          hasMore={q.hasNextPage}
          loadingMore={q.isFetchingNextPage}
          onLoadMore={() => q.fetchNextPage()}
          toolbar={
            <label className="relative">
              <span className="sr-only">Search applications</span>
              <Search size={14} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-subtle" aria-hidden />
              <Input data-search value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search by name  /" className="w-64 pl-8" />
            </label>
          }
          empty={
            <EmptyState
              icon={AppWindow}
              title={debounced ? `No applications match "${debounced}".` : "No applications yet. Create one for each customer you send webhooks to."}
              action={
                writable && !debounced ? (
                  <Button size="sm" variant="primary" onClick={() => setOpen(true)}>
                    <Plus {...ICON} aria-hidden /> New application
                  </Button>
                ) : undefined
              }
            />
          }
        />
      </Card>
      <CreateAppDialog open={open} onOpenChange={setOpen} onCreated={(a) => router.push(`/apps/${a.id}`)} />
    </>
  );
}

function CreateAppDialog({ open, onOpenChange, onCreated }: { open: boolean; onOpenChange: (v: boolean) => void; onCreated: (a: App) => void }) {
  const { register, handleSubmit, reset, setError, formState } = useForm<z.infer<typeof appSchema>>({ resolver: zodResolver(appSchema) });
  const m = useApiMutation((v: z.infer<typeof appSchema>) => api<App>("/v1/apps", { method: "POST", body: { name: v.name, external_uid: v.external_uid || undefined } }), [["apps"]]);
  return (
    <Dialog open={open} onOpenChange={(v) => (onOpenChange(v), v || reset())}>
      <DialogContent title="New application" description="Applications usually map 1:1 to one of your customers.">
        <form
          className="flex flex-col gap-4"
          onSubmit={handleSubmit(async (v) => {
            try {
              const a = await m.mutateAsync(v);
              toast.success(`Created ${a.name}`);
              onOpenChange(false);
              reset();
              onCreated(a);
            } catch (e) {
              if (e instanceof ApiError) setError("name", { message: e.problem.errors?.name ?? e.problem.detail ?? e.problem.title });
            }
          })}
        >
          <FormField id="app-name" label="Name" error={formState.errors.name?.message}>
            <Input autoFocus {...register("name")} />
          </FormField>
          <FormField id="app-uid" label="External UID (optional)" hint="Your own ID for this customer, unique per workspace." error={formState.errors.external_uid?.message}>
            <Input className="font-mono" {...register("external_uid")} />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              Create
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
