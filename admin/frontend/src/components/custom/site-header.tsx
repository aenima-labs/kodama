"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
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

function crumbs(pathname: string): Crumb[] {
  if (pathname === "/") {
    return [{ label: "Presences" }];
  }
  if (pathname.startsWith("/traces")) {
    const parts = pathname.split("/").filter((p) => p !== "");
    if (parts.length >= 2) {
      return [{ label: "Traces", href: "/traces" }, { label: parts[1]! }];
    }
    return [{ label: "Traces" }];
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
    const presenceHref = `/presences/${parts[1]}`;
    const trail: Crumb[] = [
      { label: "Presences", href: "/" },
      { label: "Presence", href: parts.length > 2 ? presenceHref : undefined },
    ];
    if (parts[2] === "runs" && parts[3]) {
      trail.push({ label: "Run" });
    } else if (parts[2] === "compare") {
      trail.push({ label: "Compare" });
    }
    return trail;
  }
  return [{ label: "Kodama" }];
}

export function SiteHeader() {
  const pathname = usePathname();
  const items = crumbs(pathname);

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
