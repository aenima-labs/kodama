"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { Fragment, useEffect, useState } from "react";

import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { api } from "@/lib/api";

type Crumb = { label: string; href?: string };

const SECTION: Record<string, string> = {
  usage: "Usage",
  sessions: "Sessions",
  data: "Data",
  onboarding: "Onboarding",
  evals: "Evals",
  settings: "Settings",
  access: "Access",
  activity: "Activity",
};

function crumbs(pathname: string, presence: string | null, presenceName: string | null): Crumb[] {
  if (pathname === "/") {
    return [{ label: "Presences" }];
  }
  if (pathname.startsWith("/evaluations")) {
    const parts = pathname.split("/").filter((p) => p !== "");
    const evaluationsHref = presence
      ? `/evaluations?presence=${encodeURIComponent(presence)}`
      : "/evaluations";
    if (parts[1] === "compare") {
      return [{ label: "Evaluations", href: evaluationsHref }, { label: "Compare" }];
    }
    if (parts[1]) {
      return [{ label: "Evaluations", href: evaluationsHref }, { label: "Run" }];
    }
    return [{ label: "Evaluations" }];
  }
  if (pathname.startsWith("/controls")) {
    return [{ label: "Controls" }];
  }
  if (pathname.startsWith("/prompts")) {
    const parts = pathname.split("/").filter((p) => p !== "");
    if (parts.length >= 2) {
      return [{ label: "Prompts", href: "/prompts" }, { label: parts[1]! }];
    }
    return [{ label: "Prompts" }];
  }
  if (pathname === "/presences/new") {
    return [{ label: "Presences", href: "/" }, { label: "Register" }];
  }
  const parts = pathname.split("/").filter((p) => p !== "");
  if (parts[0] === "presences" && parts.length >= 2) {
    const name = presenceName || "Presence";
    const base = `/presences/${parts[1]}`;
    if (parts.length === 2) {
      return [{ label: "Presences", href: "/" }, { label: name }];
    }
    const section = SECTION[parts[2] ?? ""] ?? parts[2] ?? "Presence";
    if (parts[2] === "evals" && parts[3] === "runs") {
      return [
        { label: "Presences", href: "/" },
        { label: name, href: base },
        { label: "Evals", href: `${base}/evals` },
        { label: "Run" },
      ];
    }
    if (parts[2] === "evals" && parts[3] === "compare") {
      return [
        { label: "Presences", href: "/" },
        { label: name, href: base },
        { label: "Evals", href: `${base}/evals` },
        { label: "Compare" },
      ];
    }
    return [
      { label: "Presences", href: "/" },
      { label: name, href: base },
      { label: section },
    ];
  }
  return [{ label: "Kodama" }];
}

export function SiteHeader() {
  const pathname = usePathname();
  const presence = useSearchParams().get("presence");
  const [loadedPresence, setLoadedPresence] = useState<{
    id: string;
    name: string | null;
  } | null>(null);
  const presenceId = pathname.startsWith("/presences/") ? pathname.split("/")[2] : "";

  useEffect(() => {
    if (!presenceId || presenceId === "new") {
      return;
    }
    let cancelled = false;
    api
      .presence(presenceId)
      .then((detail) => {
        if (!cancelled) {
          setLoadedPresence({ id: presenceId, name: detail.presence.display_name });
        }
      })
      .catch(() => {
        if (!cancelled) {
          setLoadedPresence({ id: presenceId, name: null });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [presenceId]);

  const presenceName =
    loadedPresence?.id === presenceId && presenceId !== "new" ? loadedPresence.name : null;

  const items = crumbs(pathname, presence, presenceName);

  return (
    <header className="flex h-(--header-height) shrink-0 items-center gap-2 border-b transition-[width,height] ease-linear group-has-data-[collapsible=icon]/sidebar-wrapper:h-(--header-height)">
      <div className="flex w-full items-center gap-1 px-4 lg:gap-2 lg:px-6">
        <SidebarTrigger className="-ml-1" />
        <Separator
          orientation="vertical"
          className="mx-2 data-vertical:h-4 data-vertical:self-auto"
        />
        <Breadcrumb>
          <BreadcrumbList>
            {items.map((item, i) => (
              <Fragment key={`${item.label}-${i}`}>
                {i > 0 ? <BreadcrumbSeparator /> : null}
                <BreadcrumbItem>
                  {item.href ? (
                    <BreadcrumbLink asChild>
                      <Link href={item.href}>{item.label}</Link>
                    </BreadcrumbLink>
                  ) : (
                    <BreadcrumbPage>{item.label}</BreadcrumbPage>
                  )}
                </BreadcrumbItem>
              </Fragment>
            ))}
          </BreadcrumbList>
        </Breadcrumb>
      </div>
    </header>
  );
}
