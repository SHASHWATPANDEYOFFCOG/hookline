"use client";
// DataTable: TanStack Table with sorting, column visibility, keyset "load more" pagination,
// loading/empty/error rows, optional row virtualisation (TanStack Virtual) and a stacked
// card layout on narrow screens so tables never cause horizontal page overflow.
import {
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type SortingState,
  type VisibilityState,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown, ArrowUp, ChevronsUpDown, Columns3 } from "lucide-react";
import * as React from "react";
import { cn } from "@/lib/cn";
import { EmptyState, ErrorState, TableSkeleton } from "./states";
import { Button, Dropdown, DropdownContent, DropdownItem, DropdownLabel, DropdownTrigger, ICON } from "./ui/primitives";

export interface DataTableProps<T> {
  columns: ColumnDef<T, unknown>[];
  data: T[] | undefined;
  loading?: boolean;
  error?: unknown;
  onRetry?: () => void;
  empty: React.ReactNode;
  getRowId: (row: T) => string;
  onRowClick?: (row: T) => void;
  rowLabel?: (row: T) => string;
  hasMore?: boolean;
  loadingMore?: boolean;
  onLoadMore?: () => void;
  virtualize?: boolean;
  caption: string;
  toolbar?: React.ReactNode;
}

export function DataTable<T>({
  columns,
  data,
  loading,
  error,
  onRetry,
  empty,
  getRowId,
  onRowClick,
  rowLabel,
  hasMore,
  loadingMore,
  onLoadMore,
  virtualize,
  caption,
  toolbar,
}: DataTableProps<T>) {
  const [sorting, setSorting] = React.useState<SortingState>([]);
  const [visibility, setVisibility] = React.useState<VisibilityState>({});
  const table = useReactTable({
    data: data ?? [],
    columns,
    state: { sorting, columnVisibility: visibility },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setVisibility,
    getRowId,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  });
  const rows = table.getRowModel().rows;
  const scrollRef = React.useRef<HTMLDivElement>(null);
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 41,
    overscan: 12,
    enabled: !!virtualize,
  });
  const visibleCols = table.getVisibleLeafColumns();
  const items = virtualize ? virtualizer.getVirtualItems() : null;
  const padTop = items && items.length ? items[0].start : 0;
  const padBottom = items && items.length ? virtualizer.getTotalSize() - items[items.length - 1].end : 0;
  const renderRows = items ? items.map((v) => rows[v.index]) : rows;

  const toggleable = table.getAllLeafColumns().filter((c) => c.getCanHide());

  return (
    <div className="flex min-w-0 flex-col">
      {(toolbar || toggleable.length > 0) && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-3 py-2">
          <div className="flex flex-wrap items-center gap-2">{toolbar}</div>
          {toggleable.length > 0 && (
            <Dropdown>
              <DropdownTrigger asChild>
                <Button size="sm" variant="ghost" aria-label="Choose visible columns">
                  <Columns3 {...ICON} aria-hidden />
                  <span className="hidden sm:inline">Columns</span>
                </Button>
              </DropdownTrigger>
              <DropdownContent>
                <DropdownLabel>Visible columns</DropdownLabel>
                {toggleable.map((c) => (
                  <DropdownItem
                    key={c.id}
                    onSelect={(e) => {
                      e.preventDefault();
                      c.toggleVisibility();
                    }}
                  >
                    <input type="checkbox" readOnly checked={c.getIsVisible()} tabIndex={-1} aria-hidden className="accent-[var(--color-accent)]" />
                    {String(c.columnDef.header)}
                  </DropdownItem>
                ))}
              </DropdownContent>
            </Dropdown>
          )}
        </div>
      )}
      {loading ? (
        <TableSkeleton cols={Math.min(visibleCols.length, 5)} />
      ) : error ? (
        <ErrorState error={error} onRetry={onRetry} />
      ) : rows.length === 0 ? (
        empty
      ) : (
        <>
          {/* Desktop/tablet: real table */}
          <div ref={scrollRef} className={cn("hidden overflow-x-auto md:block", virtualize && "max-h-140 overflow-y-auto")}>
            <table className="w-full border-collapse text-sm">
              <caption className="sr-only">{caption}</caption>
              <thead className="sticky top-0 z-[var(--z-sticky)] bg-surface">
                {table.getHeaderGroups().map((hg) => (
                  <tr key={hg.id} className="border-b border-line">
                    {hg.headers.map((h) => {
                      const sorted = h.column.getIsSorted();
                      const canSort = h.column.getCanSort();
                      return (
                        <th
                          key={h.id}
                          scope="col"
                          aria-sort={sorted === "asc" ? "ascending" : sorted === "desc" ? "descending" : undefined}
                          className="whitespace-nowrap px-4 py-2 text-left text-xs font-medium text-fg-subtle"
                        >
                          {canSort ? (
                            <button type="button" onClick={h.column.getToggleSortingHandler()} className="inline-flex items-center gap-1 hover:text-fg">
                              {flexRender(h.column.columnDef.header, h.getContext())}
                              {sorted === "asc" ? <ArrowUp size={12} aria-hidden /> : sorted === "desc" ? <ArrowDown size={12} aria-hidden /> : <ChevronsUpDown size={12} aria-hidden className="opacity-50" />}
                            </button>
                          ) : (
                            flexRender(h.column.columnDef.header, h.getContext())
                          )}
                        </th>
                      );
                    })}
                  </tr>
                ))}
              </thead>
              <tbody>
                {padTop > 0 && (
                  <tr aria-hidden>
                    <td style={{ height: padTop }} colSpan={visibleCols.length} />
                  </tr>
                )}
                {renderRows.map((row) => (
                  <tr
                    key={row.id}
                    className={cn("border-b border-line last:border-0 transition-state", onRowClick && "cursor-pointer hover:bg-surface-2 focus-visible:bg-surface-2")}
                    onClick={onRowClick ? () => onRowClick(row.original) : undefined}
                    onKeyDown={onRowClick ? (e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), onRowClick(row.original)) : undefined}
                    tabIndex={onRowClick ? 0 : undefined}
                    aria-label={onRowClick && rowLabel ? rowLabel(row.original) : undefined}
                  >
                    {row.getVisibleCells().map((cell) => (
                      <td key={cell.id} className="px-4 py-2.5 align-middle">
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </td>
                    ))}
                  </tr>
                ))}
                {padBottom > 0 && (
                  <tr aria-hidden>
                    <td style={{ height: padBottom }} colSpan={visibleCols.length} />
                  </tr>
                )}
              </tbody>
            </table>
          </div>
          {/* Mobile: stacked rows */}
          <ul className="divide-y divide-line md:hidden" aria-label={caption}>
            {rows.map((row) => (
              <li key={row.id}>
                <div
                  className={cn("flex flex-col gap-1.5 px-4 py-3", onRowClick && "cursor-pointer active:bg-surface-2")}
                  onClick={onRowClick ? () => onRowClick(row.original) : undefined}
                  onKeyDown={onRowClick ? (e) => e.key === "Enter" && onRowClick(row.original) : undefined}
                  role={onRowClick ? "button" : undefined}
                  tabIndex={onRowClick ? 0 : undefined}
                  aria-label={onRowClick && rowLabel ? rowLabel(row.original) : undefined}
                >
                  {row.getVisibleCells().map((cell) => (
                    <div key={cell.id} className="flex min-w-0 items-center justify-between gap-3 text-sm">
                      <span className="shrink-0 text-xs text-fg-subtle">{String(cell.column.columnDef.header)}</span>
                      <span className="min-w-0 truncate text-right">{flexRender(cell.column.columnDef.cell, cell.getContext())}</span>
                    </div>
                  ))}
                </div>
              </li>
            ))}
          </ul>
          {hasMore && (
            <div className="flex justify-center border-t border-line p-2">
              <Button size="sm" variant="ghost" onClick={onLoadMore} disabled={loadingMore}>
                {loadingMore ? "Loading…" : "Load more"}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  );
}

export { EmptyState };
