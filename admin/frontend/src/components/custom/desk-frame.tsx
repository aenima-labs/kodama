"use client";

import type { CSSProperties, ReactNode } from "react";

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
        style={
          {
            "--sidebar-width": "calc(var(--spacing) * 72)",
            "--header-height": "calc(var(--spacing) * 12)",
          } as CSSProperties
        }
      >
        <AppSidebar operator={operator} variant="inset" />
        <SidebarInset>
          <SiteHeader />
          <div className="flex flex-1 flex-col p-4">{children}</div>
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
  );
}
