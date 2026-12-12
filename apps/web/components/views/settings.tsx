"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { KeyRound, Plus, ScrollText, Trash2, UserPlus, Users } from "lucide-react";
import * as React from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import type * as z from "zod/mini";
import { ConfirmDialog, PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { CopyField, EmptyState } from "@/components/states";
import { StatusBadge } from "@/components/status-badge";
import { Button, Card, Dialog, DialogContent, FormField, ICON, Input, Select } from "@/components/ui/primitives";
import { ApiError, api } from "@/lib/api/client";
import { useApiKeys, useApiMutation, useAudit, useMe, useMembers } from "@/lib/api/hooks";
import type { ApiKey, AuditEntry, Member, Role } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/format";
import { apiKeySchema, memberSchema } from "@/lib/schemas";

const scopeHelp: Record<string, string> = {
  "messages:write": "Publish messages",
  "messages:read": "Read messages and attempts",
  "config:read": "Read apps, endpoints, event types",
  "config:write": "Manage apps, endpoints, event types",
};

export function ApiKeysView() {
  const q = useApiKeys();
  const [open, setOpen] = React.useState(false);
  const [revoke, setRevoke] = React.useState<ApiKey | null>(null);
  const rm = useApiMutation((id: string) => api(`/v1/api-keys/${id}`, { method: "DELETE" }), [["api-keys"]]);
  const columns: ColumnDef<ApiKey, unknown>[] = [
    { accessorKey: "name", header: "Name", cell: (c) => <span className="font-medium">{c.getValue() as string}</span> },
    { accessorKey: "prefix", header: "Key", enableSorting: false, cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}_…</span> },
    { accessorKey: "scopes", header: "Scopes", enableSorting: false, cell: (c) => <span className="font-mono text-xs text-fg-muted">{(c.getValue() as string[]).join(", ")}</span> },
    { accessorKey: "last_used_at", header: "Last used", cell: (c) => <span className="text-fg-muted">{formatRelative(c.getValue() as string | null)}</span> },
    {
      accessorKey: "revoked_at",
      header: "State",
      cell: (c) => <StatusBadge info={c.getValue() ? { tone: "disabled", label: "Revoked", icon: "ban" } : { tone: "success", label: "Active", icon: "check" }} />,
    },
    {
      id: "actions",
      header: "Actions",
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) =>
        !row.original.revoked_at && (
          <Button size="sm" variant="ghost" onClick={() => setRevoke(row.original)}>
            <Trash2 {...ICON} aria-hidden /> Revoke<span className="sr-only"> {row.original.name}</span>
          </Button>
        ),
    },
  ];
  return (
    <>
      <PageHeader
        title="API keys"
        description="Keys authenticate your backend. Only a SHA-256 hash is stored; the key is shown once."
        actions={
          <Button variant="primary" onClick={() => setOpen(true)}>
            <Plus {...ICON} aria-hidden /> New API key
          </Button>
        }
      />
      <Card>
        <DataTable
          caption="API keys"
          columns={columns}
          data={q.data?.data}
          loading={q.isLoading}
          error={q.error}
          onRetry={() => q.refetch()}
          getRowId={(k) => k.id}
          empty={<EmptyState icon={KeyRound} title="No API keys yet. Create one to publish messages from your backend." />}
        />
      </Card>
      <CreateKeyDialog open={open} onOpenChange={setOpen} />
      {revoke && (
        <ConfirmDialog
          open={!!revoke}
          onOpenChange={(v) => !v && setRevoke(null)}
          title="Revoke API key"
          description="Requests using this key fail immediately."
          confirmText={revoke.name}
          actionLabel="Revoke key"
          busy={rm.isPending}
          onConfirm={() => rm.mutate(revoke.id, { onSuccess: () => (toast.success("Key revoked"), setRevoke(null)) })}
        />
      )}
    </>
  );
}

function CreateKeyDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const [created, setCreated] = React.useState<ApiKey | null>(null);
  const { register, handleSubmit, reset, formState } = useForm<z.infer<typeof apiKeySchema>>({ resolver: zodResolver(apiKeySchema), defaultValues: { name: "", scopes: ["messages:write"] } });
  const m = useApiMutation((v: z.infer<typeof apiKeySchema>) => api<ApiKey>("/v1/api-keys", { method: "POST", body: v }), [["api-keys"]]);
  const close = (v: boolean) => {
    onOpenChange(v);
    if (!v) {
      setCreated(null);
      reset();
    }
  };
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent title={created ? "Copy your API key" : "New API key"}>
        {created ? (
          <div className="flex flex-col gap-4">
            <p role="alert" className="rounded-md border border-retrying/30 bg-retrying-soft px-3 py-2 text-sm text-retrying">
              This is the only time the full key is shown. Store it in your secrets manager now.
            </p>
            <CopyField value={created.key ?? ""} label="API key" />
            <div className="flex justify-end">
              <Button variant="primary" onClick={() => close(false)}>
                I have stored it
              </Button>
            </div>
          </div>
        ) : (
          <form
            className="flex flex-col gap-4"
            onSubmit={handleSubmit(async (v) => {
              try {
                setCreated(await m.mutateAsync(v));
              } catch (e) {
                toast.error(e instanceof ApiError ? (e.problem.detail ?? e.problem.title) : "Failed");
              }
            })}
          >
            <FormField id="key-name" label="Name" hint="Where it is used, e.g. billing-service production" error={formState.errors.name?.message}>
              <Input autoFocus {...register("name")} />
            </FormField>
            <fieldset>
              <legend className="mb-2 text-sm font-medium">Scopes</legend>
              <div className="flex flex-col gap-2">
                {Object.entries(scopeHelp).map(([s, help]) => (
                  <label key={s} className="flex items-start gap-2 text-sm">
                    <input type="checkbox" value={s} {...register("scopes")} className="mt-0.5 accent-[var(--color-accent)]" />
                    <span>
                      <span className="font-mono text-xs">{s}</span>
                      <span className="block text-xs text-fg-subtle">{help}</span>
                    </span>
                  </label>
                ))}
              </div>
              {formState.errors.scopes && <p className="mt-1 text-xs text-failing">{formState.errors.scopes.message}</p>}
            </fieldset>
            <div className="flex justify-end gap-2">
              <Button onClick={() => close(false)}>Cancel</Button>
              <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
                Create key
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

const roles: Role[] = ["owner", "admin", "developer", "viewer"];

export function MembersView() {
  const me = useMe();
  const q = useMembers();
  const [open, setOpen] = React.useState(false);
  const [remove, setRemove] = React.useState<Member | null>(null);
  const change = useApiMutation((v: { id: string; role: Role }) => api(`/v1/members/${v.id}`, { method: "PATCH", body: { role: v.role } }), [["members"]]);
  const rm = useApiMutation((id: string) => api(`/v1/members/${id}`, { method: "DELETE" }), [["members"]]);
  const err = (e: unknown) => toast.error(e instanceof ApiError ? (e.problem.detail ?? e.problem.title) : "Failed");
  const columns: ColumnDef<Member, unknown>[] = [
    { accessorKey: "email", header: "Email", cell: (c) => <span>{c.getValue() as string}{c.row.original.user_id === me.data?.user.id ? <span className="ml-2 text-xs text-fg-subtle">(you)</span> : null}</span> },
    {
      accessorKey: "role",
      header: "Role",
      cell: ({ row }) => (
        <>
          <label className="sr-only" htmlFor={`role-${row.original.user_id}`}>Role for {row.original.email}</label>
          <Select
            id={`role-${row.original.user_id}`}
            value={row.original.role}
            className="w-32"
            onChange={(e) => change.mutate({ id: row.original.user_id, role: e.target.value as Role }, { onSuccess: () => toast.success("Role updated"), onError: err })}
          >
            {roles.map((r) => (
              <option key={r} value={r}>{r}</option>
            ))}
          </Select>
        </>
      ),
    },
    { accessorKey: "created_at", header: "Member since", cell: (c) => <span className="text-fg-muted">{formatRelative(c.getValue() as string)}</span> },
    {
      id: "actions",
      header: "Actions",
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => (
        <Button size="sm" variant="ghost" onClick={() => setRemove(row.original)}>
          <Trash2 {...ICON} aria-hidden /> Remove<span className="sr-only"> {row.original.email}</span>
        </Button>
      ),
    },
  ];
  return (
    <>
      <PageHeader
        title="Members"
        description="Owners manage members. Role changes apply on the member's next request."
        actions={
          <Button variant="primary" onClick={() => setOpen(true)}>
            <UserPlus {...ICON} aria-hidden /> Add member
          </Button>
        }
      />
      <Card>
        <DataTable caption="Members" columns={columns} data={q.data?.data} loading={q.isLoading} error={q.error} onRetry={() => q.refetch()} getRowId={(m) => m.user_id} empty={<EmptyState icon={Users} title="No members." />} />
      </Card>
      <AddMemberDialog open={open} onOpenChange={setOpen} />
      {remove && (
        <ConfirmDialog
          open={!!remove}
          onOpenChange={(v) => !v && setRemove(null)}
          title="Remove member"
          description="They lose access immediately, even with an active session."
          confirmText={remove.email}
          actionLabel="Remove member"
          busy={rm.isPending}
          onConfirm={() => rm.mutate(remove.user_id, { onSuccess: () => (toast.success("Member removed"), setRemove(null)), onError: err })}
        />
      )}
    </>
  );
}

function AddMemberDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const { register, handleSubmit, reset, setError, formState } = useForm<z.infer<typeof memberSchema>>({ resolver: zodResolver(memberSchema), defaultValues: { email: "", role: "developer" } });
  const m = useApiMutation((v: z.infer<typeof memberSchema>) => api<Member>("/v1/members", { method: "POST", body: v }), [["members"]]);
  return (
    <Dialog open={open} onOpenChange={(v) => (onOpenChange(v), v || reset())}>
      <DialogContent title="Add member" description="The person must already have a Hookline account (there is no email invite in v1).">
        <form
          className="flex flex-col gap-4"
          onSubmit={handleSubmit(async (v) => {
            try {
              await m.mutateAsync(v);
              toast.success(`Added ${v.email}`);
              reset();
              onOpenChange(false);
            } catch (e) {
              if (e instanceof ApiError) setError("email", { message: e.problem.errors?.email ?? e.problem.detail ?? e.problem.title });
            }
          })}
        >
          <FormField id="m-email" label="Email" error={formState.errors.email?.message}>
            <Input type="email" autoFocus {...register("email")} />
          </FormField>
          <FormField id="m-role" label="Role" error={formState.errors.role?.message}>
            <Select {...register("role")}>
              {roles.map((r) => (
                <option key={r} value={r}>{r}</option>
              ))}
            </Select>
          </FormField>
          <div className="flex justify-end gap-2">
            <Button onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={formState.isSubmitting}>
              <Plus {...ICON} aria-hidden /> Add
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function AuditLogView() {
  const q = useAudit();
  const columns: ColumnDef<AuditEntry, unknown>[] = [
    { accessorKey: "created_at", header: "Time", cell: (c) => <time className="font-mono text-xs">{formatDateTime(c.getValue() as string)}</time> },
    { accessorKey: "action", header: "Action", cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}</span> },
    {
      accessorKey: "actor_type",
      header: "Actor",
      cell: ({ row }) => <span className="text-sm">{row.original.actor_type === "user" ? (row.original.actor_email ?? "user") : row.original.actor_type === "system" ? "Hookline (system)" : "API key"}</span>,
    },
    { accessorKey: "target_type", header: "Target", enableSorting: false, cell: ({ row }) => <span className="font-mono text-xs text-fg-muted">{row.original.target_type ? `${row.original.target_type} ${row.original.target_id?.slice(0, 8)}…` : "—"}</span> },
    {
      accessorKey: "metadata",
      header: "Details",
      enableSorting: false,
      cell: (c) => {
        const md = c.getValue() as Record<string, unknown>;
        const s = Object.keys(md).length ? JSON.stringify(md) : "—";
        return <span className="block max-w-xs truncate font-mono text-xs text-fg-subtle" title={s}>{s}</span>;
      },
    },
  ];
  return (
    <>
      <PageHeader title="Audit log" description="Security-relevant changes in this workspace, newest first." />
      <Card>
        <DataTable
          caption="Audit log"
          columns={columns}
          data={q.data?.pages.flatMap((p) => p.data)}
          loading={q.isLoading}
          error={q.error}
          onRetry={() => q.refetch()}
          getRowId={(a) => a.id}
          virtualize
          hasMore={q.hasNextPage}
          loadingMore={q.isFetchingNextPage}
          onLoadMore={() => q.fetchNextPage()}
          empty={<EmptyState icon={ScrollText} title="No audit entries yet." />}
        />
      </Card>
    </>
  );
}
