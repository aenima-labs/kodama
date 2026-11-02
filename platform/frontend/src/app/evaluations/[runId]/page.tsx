"use client";

import { use, useEffect } from "react";
import { useRouter } from "next/navigation";

import { api } from "@/lib/api";

export default function Page({
  params,
  searchParams,
}: {
  params: Promise<{ runId: string }>;
  searchParams: Promise<{ presence?: string }>;
}) {
  const { runId } = use(params);
  const query = use(searchParams);
  const router = useRouter();

  useEffect(() => {
    const presence = query.presence;
    if (presence) {
      router.replace(`/presences/${presence}/evals/runs/${runId}`);
      return;
    }
    api
      .run(runId)
      .then((doc) => router.replace(`/presences/${doc.run.presence_id}/evals/runs/${runId}`))
      .catch(() => router.replace("/"));
  }, [query.presence, router, runId]);

  return <p className="text-muted-foreground text-sm">Opening run…</p>;
}
