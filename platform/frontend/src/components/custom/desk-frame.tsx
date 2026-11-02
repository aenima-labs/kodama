"use client";

import { Suspense, type CSSProperties, type ReactNode } from "react";

import { AppSidebar } from "@/components/custom/app-sidebar";
import { SiteHeader } from "@/components/custom/site-header";
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar";
import { TooltipProvider } from "@/components/ui/tooltip";
import type { Operator } from "@/lib/api";

export function DeskFrame({
  operator,
  children,
}: {
  operator: Operator;
  children: ReactNode;
}) {
  return (
    <TooltipProvider>
      <SidebarProvider
        className="h-svh overflow-hidden"
        style={
          {
            "--sidebar-width": "calc(var(--spacing) * 72)",
            "--header-height": "calc(var(--spacing) * 12)",
          } as CSSProperties
        }
      >
        <AppSidebar operator={operator} variant="inset" />
        <SidebarInset className="min-h-0 overflow-hidden">
          <Suspense fallback={<div className="h-(--header-height) shrink-0 border-b" />}>
            <SiteHeader />
          </Suspense>
          <div className="flex min-h-0 flex-1 flex-col overflow-y-auto p-4">{children}</div>
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
  );
}
