"use client";

import { use } from "react";

import { EvalRunView } from "@/components/custom/eval-run-view";

export default function Page({ params }: { params: Promise<{ runId: string }> }) {
  const { runId } = use(params);
  return <EvalRunView runId={runId} />;
}
