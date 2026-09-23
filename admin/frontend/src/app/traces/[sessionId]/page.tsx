"use client";

import { use } from "react";

import { TraceDesk } from "@/components/custom/trace-desk";

export default function Page({ params }: { params: Promise<{ sessionId: string }> }) {
  const { sessionId } = use(params);
  return <TraceDesk sessionId={sessionId} />;
}
