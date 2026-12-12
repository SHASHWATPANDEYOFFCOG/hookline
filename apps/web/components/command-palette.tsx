"use client";
import { Command } from "cmdk";
import { Activity, Mail, Search, type LucideIcon } from "lucide-react";
import { useRouter } from "next/navigation";
import * as React from "react";
import { useApps } from "@/lib/api/hooks";
import { nav, rank } from "./console-shell";
import { Dialog, DialogContent, ICON } from "./ui/primitives";

export function CommandPalette({ open, onOpenChange, role }: { open: boolean; onOpenChange: (v: boolean) => void; role: keyof typeof rank }) {
  const router = useRouter();
  const apps = useApps();
  const [q, setQ] = React.useState("");
  const go = (href: string) => {
    onOpenChange(false);
    setQ("");
    router.push(href);
  };
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(q.trim());
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Command palette" className="max-w-xl p-0 [&>div:first-child]:hidden">
        <Command label="Command palette" className="flex flex-col" shouldFilter={!uuid}>
          <div className="flex items-center gap-2 border-b border-line px-3">
            <Search {...ICON} className="text-fg-subtle" aria-hidden />
            <Command.Input value={q} onValueChange={setQ} placeholder="Jump to a page, application or message ID…" className="h-11 flex-1 bg-transparent text-sm outline-none placeholder:text-fg-subtle" />
          </div>
          <Command.List className="max-h-80 overflow-y-auto p-1.5">
            <Command.Empty className="px-3 py-6 text-center text-sm text-fg-muted">No results.</Command.Empty>
            {uuid && (
              <Command.Group heading="Lookup" className="text-xs text-fg-subtle [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5">
                <PaletteItem onSelect={() => go(`/messages/${q.trim()}`)} icon={Mail} label={`Open message ${q.trim()}`} />
              </Command.Group>
            )}
            <Command.Group heading="Pages" className="text-xs text-fg-subtle [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5">
              {nav.flatMap((g) => g.items).filter((i) => !i.minRole || rank[role] >= rank[i.minRole]).map((i) => (
                <PaletteItem key={i.href} onSelect={() => go(i.href)} icon={i.icon} label={i.label} />
              ))}
            </Command.Group>
            <Command.Group heading="Applications" className="text-xs text-fg-subtle [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5">
              {(apps.data?.pages.flatMap((p) => p.data) ?? []).slice(0, 20).map((a) => (
                <PaletteItem key={a.id} onSelect={() => go(`/apps/${a.id}`)} icon={Activity} label={a.name} />
              ))}
            </Command.Group>
          </Command.List>
        </Command>
      </DialogContent>
    </Dialog>
  );
}

function PaletteItem({ onSelect, icon: Icon, label }: { onSelect: () => void; icon: LucideIcon; label: string }) {
  return (
    <Command.Item onSelect={onSelect} value={label} className="flex cursor-default items-center gap-2.5 rounded-md px-2 py-2 text-sm text-fg data-[selected=true]:bg-surface-2">
      <Icon {...ICON} className="text-fg-muted" aria-hidden />
      {label}
    </Command.Item>
  );
}
