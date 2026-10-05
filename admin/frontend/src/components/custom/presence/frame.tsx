"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { api, type PresenceDetail, type PresenceSummary } from "@/lib/api";
import { formatWhen } from "@/components/custom/presence/format";

const NAV = [
  { href: "", label: "Overview" },
  { href: "/usage", label: "Usage" },
  { href: "/sessions", label: "Sessions" },
  { href: "/data", label: "Data" },
  { href: "/onboarding", label: "Onboarding" },
  { href: "/evals", label: "Evals" },
  { href: "/settings", label: "Settings" },
  { href: "/access", label: "Access" },
  { href: "/activity", label: "Activity" },
] as const;

type PresenceContextValue = {
  presenceId: string;
  detail: PresenceDetail;
  summary: PresenceSummary | null;
  summaryError: string | null;
  reload: () => void;
};

const PresenceContext = createContext<PresenceContextValue | null>(null);

export function usePresence(): PresenceContextValue {
  const value = useContext(PresenceContext);
  if (value === null) {
    throw new Error("usePresence outside a presence page");
  }
  return value;
}

export function PresenceFrame({
  presenceId,
  children,
}: {
  presenceId: string;
  children: React.ReactNode;
}) {
  const pathname = usePathname();
  const [detail, setDetail] = useState<PresenceDetail | null>(null);
  const [summary, setSummary] = useState<PresenceSummary | null>(null);
  const [summaryError, setSummaryError] = useState<string | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [tick, setTick] = useState(0);

  useEffect(() => {
    let cancelled = false;
    api
      .presence(presenceId)
      .then((next) => {
        if (!cancelled) {
          setDetail(next);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      });
    api
      .summary(presenceId)
      .then((next) => {
        if (!cancelled) {
          setSummary(next);
          setSummaryError(null);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setSummary(null);
          setSummaryError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [presenceId, tick]);

  if (error) {
    throw error;
  }
  if (detail === null) {
    return <p className="text-muted-foreground text-sm">Loading presence…</p>;
  }

  const base = `/presences/${presenceId}`;
  const presence = detail.presence;
  const runtime = summary?.runtime;
  const live = runtime?.live === true;

  return (
    <PresenceContext.Provider
      value={{
        presenceId,
        detail,
        summary,
        summaryError,
        reload: () => setTick((n) => n + 1),
      }}
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-lg font-semibold">{presence.display_name}</h1>
              <Badge variant="outline">{presence.status}</Badge>
              <Badge variant="outline">{presence.kind}</Badge>
              {live ? <Badge>Live</Badge> : null}
            </div>
            <p className="text-muted-foreground font-mono text-sm">{presence.slug}</p>
            <p className="text-muted-foreground text-sm">
              {live && runtime?.online_since
                ? `Live now, ${runtime.live_role || "session"} since ${formatWhen(runtime.online_since)}`
                : runtime?.last_talked_at
                  ? `Last talked ${formatWhen(runtime.last_talked_at)}`
                  : "No conversations yet"}
            </p>
            <p className="text-muted-foreground text-sm">
              Created {presence.created_by || "—"} · {formatWhen(presence.created_at)}
              {presence.activated_at ? ` · Active since ${formatWhen(presence.activated_at)}` : ""}
            </p>
          </div>
        </div>
        <nav className="flex flex-wrap gap-1 border-b pb-2">
          {NAV.map((item) => {
            const href = `${base}${item.href}`;
            const active = item.href === "" ? pathname === base : pathname.startsWith(href);
            return (
              <Link
                key={item.href}
                href={href}
                className={
                  active
                    ? "bg-muted rounded-md px-2 py-1 text-sm font-medium"
                    : "text-muted-foreground hover:bg-muted rounded-md px-2 py-1 text-sm"
                }
              >
                {item.label}
              </Link>
            );
          })}
        </nav>
        {children}
      </div>
    </PresenceContext.Provider>
  );
}
