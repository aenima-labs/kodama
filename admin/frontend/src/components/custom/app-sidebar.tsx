"use client";

import type { ComponentProps } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  FileTextIcon,
  LayoutGridIcon,
  ListChecksIcon,
  PlusIcon,
  SlidersHorizontalIcon,
  TreeDeciduousIcon,
} from "lucide-react";

import { NavUser } from "@/components/custom/nav-user";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from "@/components/ui/sidebar";
import type { Operator } from "@/lib/api";

const nav = [
  {
    title: "Presences",
    href: "/",
    icon: LayoutGridIcon,
    isActive: (pathname: string) =>
      pathname === "/" ||
      (pathname.startsWith("/presences") && pathname !== "/presences/new"),
  },
  {
    title: "Evaluations",
    href: "/evaluations",
    icon: ListChecksIcon,
    isActive: (pathname: string) => pathname.startsWith("/evaluations"),
  },
  {
    title: "Prompts",
    href: "/prompts",
    icon: FileTextIcon,
    isActive: (pathname: string) => pathname.startsWith("/prompts"),
  },
  {
    title: "Controls",
    href: "/controls",
    icon: SlidersHorizontalIcon,
    isActive: (pathname: string) => pathname.startsWith("/controls"),
  },
];

export function AppSidebar({
  operator,
  ...props
}: { operator: Operator } & ComponentProps<typeof Sidebar>) {
  const pathname = usePathname();

  return (
    <Sidebar {...props} collapsible="icon">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild className="data-[slot=sidebar-menu-button]:p-1.5!">
              <Link href="/">
                <TreeDeciduousIcon className="text-sidebar-primary size-5!" />
                <span className="font-display text-base font-semibold tracking-[0.3em] uppercase">Kodama</span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupContent>
            <SidebarMenu>
              {nav.map((item) => (
                <SidebarMenuItem key={item.href}>
                  <SidebarMenuButton
                    asChild
                    isActive={item.isActive(pathname)}
                    tooltip={item.title}
                  >
                    <Link href={item.href}>
                      <item.icon />
                      <span>{item.title}</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ))}
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  isActive={pathname === "/presences/new"}
                  tooltip="Register"
                >
                  <Link href="/presences/new">
                    <PlusIcon />
                    <span>Register</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>
        <NavUser operator={operator} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
