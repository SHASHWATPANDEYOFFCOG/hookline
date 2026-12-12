"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { Archive, ArchiveRestore, Plus, Tags } from "lucide-react";
import * as React from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import type * as z from "zod/mini";
import { PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { EmptyState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, Dialog, DialogContent, FormField, ICON, Input } from "@/components/ui/primitives";
import { ApiError, api } from "@/lib/api/client";
import { useApiMutation, useEventTypes, useMe } from "@/lib/api/hooks";
import type { EventType } from "@/lib/api/types";
import { formatRelative } from "@/lib/format";
import { eventTypeSchema } from "@/lib/schemas";
import { canWrite } from "@/lib/roles";

export function EventTypesView() {
  const me = useMe();
  const q = useEventTypes();
  const [open, setOpen] = React.useState(false);
  const writable = canWrite(me.data?.role);
  const archive = useApiMutation((v: { id: string; archived: boolean }) => api<EventType>(`/v1/event-types/${v.id}`, { method: "PATCH", body: { archived: v.archived } }), [["event-types"]]);
  const columns: ColumnDef<EventType, unknown>[] = [
    { accessorKey: "name", header: "Name", cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}</span> },
    { accessorKey: "description", header: "Description", enableSorting: false, cell: (c) => <span className="text-fg-muted">{(c.getValue() as string) || "—"}</span> },
    {
      accessorKey: "archived_at",
      header: "State",
      cell: (c) => <StatusBadge info={c.getValue() ? { tone: "disabled", label: "Archived", icon: "ban" } : { tone: "success", label: "Active", icon: "check" }} />,
    },
    { accessorKey: "created_at", header: "Created", cell: (c) => <span className="text-fg-muted">{formatRelative(c.getValue() as string)}</span> },
    ...(writable
      ? [
          {
            id: "actions",
            header: "Actions",
            enableSorting: false,
            enableHiding: false,
            cell: ({ row }) => {
              const archived = !!row.original.archived_at;
              return (
                <Button size="sm" variant="ghost" onClick={() => archive.mutate({ id: row.original.id, archived: !archived }, { onSuccess: () => toast.success(archived ? "Restored" : "Archived") })}>
                  {archived ? <ArchiveRestore {...ICON} aria-hidden /> : <Archive {...ICON} aria-hidden />}
                  {archived ? "Restore" : "Archive"}
                  <span className="sr-only"> {row.original.name}</span>
                </Button>
              );
            },
          } as ColumnDef<EventType, unknown>,
        ]
      : []),
  ];
  return (
    <>
      <PageHeader
        title="Event types"
        description="Publishing an undefined or archived event type is rejected with 422."
        actions={
          writable && (
            <Button variant="primary" onClick={() => setOpen(true)}>
              <Plus {...ICON} aria-hidden /> New event type
            </Button>
          )
        }
      />
      <Card>
        <DataTable
          caption="Event types"
          columns={columns}
          data={q.data?.data}
          loading={q.isLoading}
          error={q.error}
          onRetry={() => q.refetch()}
          getRowId={(e) => e.id}
          empty={<EmptyState icon={Tags} title="No event types yet. Define one, e.g. invoice.paid, before publishing." />}
        />
      </Card>
      <CreateEventTypeDialog open={open} onOpenChange={setOpen} />
    </>
  );
}

function CreateEventTypeDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const { register, handleSubmit, reset, setError, formState } = useForm<z.infer<typeof eventTypeSchema>>({ resolver: zodResolver(eventTypeSchema) });
  const m = useApiMutation((v: z.infer<typeof eventTypeSchema>) => api<EventType>("/v1/event-types", { method: "POST", body: { name: v.name, description: v.description || undefined } }), [["event-types"]]);
  return (
    <Dialog open={open} onOpenChange={(v) => (onOpenChange(v), v || reset())}>
      <DialogContent title="New event type">
        <form
          className="flex flex-col gap-4"
          onSubmit={handleSubmit(async (v) => {
            try {
              await m.mutateAsync(v);
              toast.success(`Defined ${v.name}`);
              reset();
              onOpenChange(false);
            } catch (e) {
              if (e instanceof ApiError) setError("name", { message: e.problem.errors?.name ?? e.problem.detail ?? e.problem.title });
            }
          })}
        >
          <FormField id="et-name" label="Name" hint="e.g. invoice.paid" error={formState.errors.name?.message}>
            <Input autoFocus className="font-mono" {...register("name")} />
          </FormField>
          <FormField id="et-desc" label="Description (optional)" error={formState.errors.description?.message}>
            <Input {...register("description")} />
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
