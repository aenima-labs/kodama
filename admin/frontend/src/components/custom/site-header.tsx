"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { Fragment } from "react";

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

type Crumb = { label: string; href?: string };

function crumbs(pathname: string, presence: string | null): Crumb[] {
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
    return [{ label: "Presences", href: "/" }, { label: "Presence" }];
  }
  return [{ label: "Kodama" }];
}

export function SiteHeader() {
  const pathname = usePathname();
  const presence = useSearchParams().get("presence");
  const items = crumbs(pathname, presence);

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
