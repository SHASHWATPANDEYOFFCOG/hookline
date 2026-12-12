"use client";
import type { ColumnDef } from "@tanstack/react-table";
import { Download, Mail, Search } from "lucide-react";
import { useRouter } from "next/navigation";
import * as React from "react";
import { PageHeader } from "@/components/common";
import { DataTable } from "@/components/data-table";
import { EmptyState } from "@/components/states";
import { toast } from "sonner";
import { Button, Card, Dropdown, DropdownContent, DropdownItem, DropdownLabel, DropdownTrigger, ICON, Input, Select } from "@/components/ui/primitives";
import { ApiError, download, qs } from "@/lib/api/client";
import { useApps, useEventTypes, useMe, useMessages, type MessageFilters } from "@/lib/api/hooks";
import type { Message } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/format";

const ranges: Record<string, number | null> = { "1h": 3_600_000, "24h": 86_400_000, "7d": 7 * 86_400_000, "30d": 30 * 86_400_000, all: null };

export function MessagesView() {
  const router = useRouter();
  const apps = useApps();
  const ets = useEventTypes();
  const [appId, setAppId] = React.useState("");
  const [eventType, setEventType] = React.useState("");
  const [range, setRange] = React.useState("24h");
  const [lookup, setLookup] = React.useState("");
  const filters: MessageFilters = { app_id: appId || undefined, event_type: eventType || undefined, range_ms: ranges[range] };
  const q = useMessages(filters);
  const me = useMe();
  const canExport = me.data?.role === "admin" || me.data?.role === "owner";
  const exportAs = async (format: "ndjson" | "csv") => {
    const after = ranges[range] ? new Date(Date.now() - ranges[range]!).toISOString() : undefined;
    try {
      await download(`/v1/messages/export${qs({ format, app_id: appId || undefined, event_type: eventType || undefined, after })}`, `hookline-messages.${format}`);
      toast.success("Export started");
    } catch (e) {
      toast.error(e instanceof ApiError ? (e.problem.detail ?? e.problem.title) : "Export failed");
    }
  };
  const appName = (id: string) => apps.data?.pages.flatMap((p) => p.data).find((a) => a.id === id)?.name ?? id.slice(0, 8);
  const columns: ColumnDef<Message, unknown>[] = [
    { accessorKey: "created_at", header: "Created", cell: (c) => <time className="font-mono text-xs" title={formatRelative(c.getValue() as string)}>{formatDateTime(c.getValue() as string)}</time> },
    { accessorKey: "event_type", header: "Event type", cell: (c) => <span className="font-mono text-xs">{c.getValue() as string}</span> },
    { accessorKey: "application_id", header: "Application", cell: (c) => appName(c.getValue() as string) },
    { accessorKey: "id", header: "Message ID", enableSorting: false, cell: (c) => <span className="font-mono text-xs text-fg-muted">{c.getValue() as string}</span> },
  ];
  const uuidOk = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(lookup.trim());
  return (
    <>
      <PageHeader
        title="Messages"
        description="Every event published to Hookline, newest first."
        actions={
          canExport && (
            <Dropdown>
              <DropdownTrigger asChild>
                <Button>
                  <Download {...ICON} aria-hidden /> Export
                </Button>
              </DropdownTrigger>
              <DropdownContent>
                <DropdownLabel>Current filters, with payloads (audited)</DropdownLabel>
                <DropdownItem onSelect={() => exportAs("csv")}>CSV</DropdownItem>
                <DropdownItem onSelect={() => exportAs("ndjson")}>NDJSON</DropdownItem>
              </DropdownContent>
            </Dropdown>
          )
        }
      />
      <Card>
        <DataTable
          caption="Messages"
          columns={columns}
          data={q.data?.pages.flatMap((p) => p.data)}
          loading={q.isLoading}
          error={q.error}
          onRetry={() => q.refetch()}
          getRowId={(m) => m.id}
          onRowClick={(m) => router.push(`/messages/${m.id}`)}
          rowLabel={(m) => `Open message ${m.event_type} ${m.id}`}
          hasMore={q.hasNextPage}
          loadingMore={q.isFetchingNextPage}
          onLoadMore={() => q.fetchNextPage()}
          toolbar={
            <>
              <form
                className="flex items-center gap-1"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (uuidOk) router.push(`/messages/${lookup.trim()}`);
                }}
              >
                <label className="relative">
                  <span className="sr-only">Find message by ID</span>
                  <Search size={14} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-subtle" aria-hidden />
                  <Input data-search value={lookup} onChange={(e) => setLookup(e.target.value)} placeholder="Message ID  /" className="w-72 pl-8 font-mono text-xs" />
                </label>
                <Button type="submit" size="sm" disabled={!uuidOk}>
                  Open
                </Button>
              </form>
              <label className="sr-only" htmlFor="f-app">Application</label>
              <Select id="f-app" value={appId} onChange={(e) => setAppId(e.target.value)} className="w-44">
                <option value="">All applications</option>
                {apps.data?.pages.flatMap((p) => p.data).map((a) => (
                  <option key={a.id} value={a.id}>{a.name}</option>
                ))}
              </Select>
              <label className="sr-only" htmlFor="f-et">Event type</label>
              <Select id="f-et" value={eventType} onChange={(e) => setEventType(e.target.value)} className="w-44">
                <option value="">All event types</option>
                {ets.data?.data.map((e) => (
                  <option key={e.id} value={e.name}>{e.name}</option>
                ))}
              </Select>
              <label className="sr-only" htmlFor="f-range">Time range</label>
              <Select id="f-range" value={range} onChange={(e) => setRange(e.target.value)} className="w-32">
                <option value="1h">Last hour</option>
                <option value="24h">Last 24 h</option>
                <option value="7d">Last 7 days</option>
                <option value="30d">Last 30 days</option>
                <option value="all">All time</option>
              </Select>
            </>
          }
          empty={<EmptyState icon={Mail} title="No messages match these filters. Publish with POST /v1/apps/{app_id}/messages." />}
        />
      </Card>
    </>
  );
}
