"use client";

import { use } from "react";

import { CompareView } from "@/components/custom/compare-view";

export default function Page({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ a?: string; b?: string }>;
}) {
  const { id } = use(params);
  const query = use(searchParams);
  if (!query.a || !query.b) {
    throw new Error("compare requires query a and b run ids");
  }
  return <CompareView presenceId={id} a={query.a} b={query.b} />;
}
