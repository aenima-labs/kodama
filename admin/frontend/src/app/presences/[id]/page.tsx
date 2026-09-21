"use client";

import { use } from "react";

import { PresenceDesk } from "@/components/custom/presence-desk";

export default function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  return <PresenceDesk presenceId={id} />;
}
