"use client";

import { use } from "react";

import { EvalRunView } from "@/components/custom/eval-run-view";

export default function Page({
  params,
}: {
  params: Promise<{ id: string; runId: string }>;
}) {
  const { id, runId } = use(params);
  return <EvalRunView presenceId={id} runId={runId} />;
}
