"use client";

import { use, useEffect } from "react";
import { useRouter } from "next/navigation";

export default function Page({
  searchParams,
}: {
  searchParams: Promise<{ presence?: string; a?: string; b?: string }>;
}) {
  const query = use(searchParams);
  const router = useRouter();

  useEffect(() => {
    if (query.presence && query.a && query.b) {
      router.replace(
        `/presences/${query.presence}/evals/compare?a=${encodeURIComponent(query.a)}&b=${encodeURIComponent(query.b)}`,
      );
      return;
    }
    router.replace(query.presence ? `/presences/${query.presence}/evals` : "/");
  }, [query.a, query.b, query.presence, router]);

  return <p className="text-muted-foreground text-sm">Opening comparison…</p>;
}
