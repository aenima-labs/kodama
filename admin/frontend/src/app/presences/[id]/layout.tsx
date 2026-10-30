"use client";

import { use } from "react";

import { PresenceFrame } from "@/components/custom/presence/frame";

export default function Layout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ id: string }>;
}) {
  const { id } = use(params);
  return <PresenceFrame presenceId={id}>{children}</PresenceFrame>;
}
