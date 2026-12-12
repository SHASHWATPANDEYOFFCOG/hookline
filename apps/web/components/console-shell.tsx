"use client";
import { useQueryClient } from "@tanstack/react-query";
import { Command } from "cmdk";
import {
  Activity,
  AppWindow,
  BookOpen,
  ChevronsUpDown,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Mail,
  Menu,
  Moon,
  Network,
  ScrollText,
  Search,
  Sun,
  Tags,
  Users,
  Webhook,
  X,
  type LucideIcon,
} from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import * as React from "react";
import { browser } from "react-dom";
import { api, getSession, logout, onSessionChange, refresh, setSession } from "@/lib/api/client";
import { useApps, useMe } from "@/lib/api/hooks";
import type { Session } from "@/lib/api/types";
import { cn } from "@/lib/cn";
import { useShortcuts } from "@/lib/use-shortcuts";
import { Button, Dialog, DialogContent, Dropdown, DropdownContent, DropdownItem, DropdownLabel, DropdownSeparator, DropdownTrigger, ICON, Kbd, Skeleton } from "./ui/primitives";

interface NavItem {
  href: string;
  label: string;
  icon: LucideIcon;
  minRole?: "admin" | "owner";
}

const nav: { section: string; items: NavItem[] }[] = [
  {
    section: "Operate",
    items: [
      { href: "/", label: "Overview", icon: LayoutDashboard },
      { href: "/apps", label: "Applications", icon: AppWindow },
      { href: "/messages", label: "Messages", icon: Mail },
      { href: "/event-types", label: "Event types", icon: Tags },
      { href: "/system", label: "System", icon: Network },
    ],
  },
  {
    section: "Settings",
    items: [
      { href: "/settings/api-keys", label: "API keys", icon: KeyRound, minRole: "admin" },
      { href: "/settings/members", label: "Members", icon: Users, minRole: "owner" },
      { href: "/settings/audit-log", label: "Audit log", icon: ScrollText, minRole: "admin" },
      { href: "/docs", label: "API reference", icon: BookOpen },
    ],
  },
];

const rank = { viewer: 1, developer: 2, admin: 3, owner: 4 } as const;

function useTheme() {
  const [theme, setTheme] = React.useState<"dark" | "light">(() =>
    typeof document !== "undefined" && document.documentElement.classList.contains("light") ? "light" : "dark",
  );
  const toggle = () => {
    const next = theme === "dark" ? "light" : "dark";
    document.documentElement.classList.remove("dark", "light");
    document.documentElement.classList.add(next);
    localStorage.setItem("hl-theme", next);
    setTheme(next);
  };
  return { theme, toggle };
}

/** ConsoleShell renders only in the browser (the access token lives in memory). */
export function ConsoleShell({ children }: { children: React.ReactNode }) {
  return (
    <React.Suspense fallback={<ShellSkeleton />}>
      <AuthedShell>{children}</AuthedShell>
    </React.Suspense>
  );
}

function ShellSkeleton() {
  return (
    <div className="flex min-h-dvh">
      <div className="hidden w-60 border-r border-line bg-surface p-4 lg:block">
        <Skeleton className="mb-6 h-6 w-28" />
        {Array.from({ length: 7 }).map((_, i) => (
          <Skeleton key={i} className="mb-3 h-5 w-40" />
        ))}
      </div>
      <div className="flex-1 p-6">
        <Skeleton className="mb-6 h-7 w-48" />
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
          {Array.from({ length: 5 }).map((_, i) => (
            <Skeleton key={i} className="h-24" />
          ))}
        </div>
      </div>
    </div>
  );
}

let bootstrap: Promise<Session | null> | null = null;

/** bootstrapSession tries the refresh cookie once per page load to restore a session. */
function bootstrapSession(): Promise<Session | null> {
  const current = getSession();
  if (current) return Promise.resolve(current);
  if (!bootstrap) bootstrap = refresh();
  return bootstrap;
}

function AuthedShell({ children }: { children: React.ReactNode }) {
  React.use(browser("The console keeps its access token in memory, so it renders in the browser."));
  const router = useRouter();
  const pathname = usePathname();
  const restored = React.use(bootstrapSession());
  const [session, setLocal] = React.useState(getSession() ?? restored);
  React.useEffect(() => onSessionChange(setLocal), []);
  React.useEffect(() => {
    if (!session) router.replace(`/login?next=${encodeURIComponent(pathname)}`);
  }, [session, router, pathname]);
  if (!session) return <ShellSkeleton />;
  return <Shell session={session}>{children}</Shell>;
}

function Shell({ session, children }: { session: Session; children: React.ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const qc = useQueryClient();
  const me = useMe();
  const { theme, toggle } = useTheme();
  const [paletteOpen, setPaletteOpen] = React.useState(false);
  const [helpOpen, setHelpOpen] = React.useState(false);
  const [navOpen, setNavOpen] = React.useState(false);
  const role = me.data?.role ?? session.tenant.role;

  const shortcuts = [
    { keys: "mod+k", description: "Open command palette", run: () => setPaletteOpen(true) },
    {
      keys: "/",
      description: "Focus search",
      run: () => {
        const el = document.querySelector<HTMLInputElement>("[data-search]");
        if (el) el.focus();
        else setPaletteOpen(true);
      },
    },
    { keys: "g o", description: "Go to overview", run: () => router.push("/") },
    { keys: "g a", description: "Go to applications", run: () => router.push("/apps") },
    { keys: "g m", description: "Go to messages", run: () => router.push("/messages") },
    { keys: "g e", description: "Go to event types", run: () => router.push("/event-types") },
    { keys: "?", description: "Show keyboard shortcuts", run: () => setHelpOpen(true) },
  ];
  useShortcuts(shortcuts);

  const switchTenant = async (tenantId: string) => {
    const s = await api<Session>("/v1/auth/switch-tenant", { method: "POST", body: { tenant_id: tenantId } });
    setSession(s);
    qc.clear();
    router.push("/");
  };

  const sidebar = (
    <nav aria-label="Primary" className="flex h-full flex-col gap-6 px-3 py-4">
      <Link href="/" className="flex items-center gap-2 px-2 text-md font-semibold tracking-tight">
        <span className="flex h-7 w-7 items-center justify-center rounded-md bg-accent text-accent-fg">
          <Webhook size={16} strokeWidth={2} aria-hidden />
        </span>
        Hookline
      </Link>
      {nav.map((g) => (
        <div key={g.section} className="flex flex-col gap-0.5">
          <p className="px-2 pb-1 text-xs font-medium uppercase tracking-wider text-fg-subtle">{g.section}</p>
          {g.items
            .filter((i) => !i.minRole || rank[role] >= rank[i.minRole])
            .map((i) => {
              const active = i.href === "/" ? pathname === "/" : pathname.startsWith(i.href);
              return (
                <Link
                  key={i.href}
                  href={i.href}
                  aria-current={active ? "page" : undefined}
                  onClick={() => setNavOpen(false)}
                  className={cn(
                    "relative flex h-8 items-center gap-2.5 rounded-md px-2 text-sm transition-state",
                    active ? "bg-surface-2 text-fg" : "text-fg-muted hover:bg-surface-2 hover:text-fg",
                  )}
                >
                  {active && <span aria-hidden className="absolute left-0 top-1.5 bottom-1.5 w-0.5 rounded-full bg-accent" />}
                  <i.icon {...ICON} aria-hidden />
                  {i.label}
                </Link>
              );
            })}
        </div>
      ))}
      <div className="mt-auto px-2 text-xs text-fg-subtle">
        Press <Kbd>?</Kbd> for shortcuts
      </div>
    </nav>
  );

  return (
    <div className="flex min-h-dvh">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[var(--z-toast)] focus:rounded-md focus:bg-surface focus:px-3 focus:py-2">
        Skip to content
      </a>
      <aside className="sticky top-0 z-[var(--z-sidebar)] hidden h-dvh w-60 shrink-0 border-r border-line bg-surface lg:block">{sidebar}</aside>
      {navOpen && (
        <div className="fixed inset-0 z-[var(--z-overlay)] lg:hidden">
          <div className="absolute inset-0 bg-black/50" onClick={() => setNavOpen(false)} aria-hidden />
          <aside className="absolute inset-y-0 left-0 w-64 border-r border-line bg-surface animate-enter">
            <Button variant="ghost" size="icon" className="absolute right-2 top-3" onClick={() => setNavOpen(false)} aria-label="Close navigation">
              <X {...ICON} aria-hidden />
            </Button>
            {sidebar}
          </aside>
        </div>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-[var(--z-sticky)] flex h-12 items-center gap-2 border-b border-line bg-canvas/90 px-3 backdrop-blur-sm sm:px-4">
          <Button variant="ghost" size="icon" className="lg:hidden" onClick={() => setNavOpen(true)} aria-label="Open navigation">
            <Menu {...ICON} aria-hidden />
          </Button>
          <Dropdown>
            <DropdownTrigger asChild>
              <Button variant="ghost" size="sm" className="max-w-56" aria-label="Switch workspace">
                <span className="truncate font-medium text-fg">{session.tenant.name}</span>
                <span className="hidden rounded-sm bg-surface-2 px-1.5 text-xs text-fg-subtle sm:inline">{role}</span>
                <ChevronsUpDown size={14} aria-hidden />
              </Button>
            </DropdownTrigger>
            <DropdownContent align="start">
              <DropdownLabel>Workspaces</DropdownLabel>
              {(me.data?.tenants ?? []).map((t) => (
                <DropdownItem key={t.id} onSelect={() => t.id !== me.data?.tenant_id && switchTenant(t.id)}>
                  <span className="flex-1 truncate">{t.name}</span>
                  <span className="text-xs text-fg-subtle">{t.id === me.data?.tenant_id ? "current" : t.role}</span>
                </DropdownItem>
              ))}
            </DropdownContent>
          </Dropdown>
          <div className="flex-1" />
          <Button variant="secondary" size="sm" onClick={() => setPaletteOpen(true)} className="w-9 justify-center px-0 text-fg-muted sm:w-56 sm:justify-start sm:px-2.5" aria-label="Search and run commands">
            <Search {...ICON} aria-hidden />
            <span className="hidden flex-1 text-left sm:inline">Search or jump to…</span>
            <span className="hidden sm:inline">
              <Kbd>Ctrl K</Kbd>
            </span>
          </Button>
          <Button variant="ghost" size="icon" onClick={toggle} aria-label={`Switch to ${theme === "dark" ? "light" : "dark"} theme`}>
            {theme === "dark" ? <Sun {...ICON} aria-hidden /> : <Moon {...ICON} aria-hidden />}
          </Button>
          <Dropdown>
            <DropdownTrigger asChild>
              <Button variant="ghost" size="icon" aria-label="Account menu">
                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-surface-3 text-xs font-semibold uppercase">{session.user.email[0]}</span>
              </Button>
            </DropdownTrigger>
            <DropdownContent>
              <DropdownLabel>{session.user.email}</DropdownLabel>
              <DropdownSeparator />
              <DropdownItem
                onSelect={async () => {
                  await logout();
                  qc.clear();
                  router.replace("/login");
                }}
              >
                <LogOut {...ICON} aria-hidden /> Sign out
              </DropdownItem>
            </DropdownContent>
          </Dropdown>
        </header>
        <main id="main" className="mx-auto w-full max-w-350 flex-1 px-3 py-5 sm:px-6">
          {children}
        </main>
      </div>
      <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} role={role} />
      <Dialog open={helpOpen} onOpenChange={setHelpOpen}>
        <DialogContent title="Keyboard shortcuts">
          <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-2.5 text-sm">
            {shortcuts.map((s) => (
              <React.Fragment key={s.keys}>
                <dt className="flex gap-1">
                  {s.keys.split(" ").map((k) => (
                    <Kbd key={k}>{k === "mod+k" ? "Ctrl K" : k}</Kbd>
                  ))}
                </dt>
                <dd className="text-fg-muted">{s.description}</dd>
              </React.Fragment>
            ))}
          </dl>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function CommandPalette({ open, onOpenChange, role }: { open: boolean; onOpenChange: (v: boolean) => void; role: keyof typeof rank }) {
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
