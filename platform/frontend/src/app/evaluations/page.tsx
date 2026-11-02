"use client";

import { use } from "react";

import { EvaluationsDesk } from "@/components/custom/presence-evals";

export default function Page({
  searchParams,
}: {
  searchParams: Promise<{ presence?: string }>;
}) {
  const query = use(searchParams);
  return <EvaluationsDesk presenceId={query.presence ?? ""} />;
}
