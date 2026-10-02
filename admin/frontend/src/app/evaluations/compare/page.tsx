"use client";

import { use } from "react";

import { CompareView } from "@/components/custom/compare-view";

export default function Page({
  searchParams,
}: {
  searchParams: Promise<{ a?: string; b?: string }>;
}) {
  const query = use(searchParams);
  if (!query.a || !query.b) {
    throw new Error("compare requires query a and b run ids");
  }
  return <CompareView a={query.a} b={query.b} />;
}
