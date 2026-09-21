"use client";

import { Button } from "@/components/ui/button";

export default function ErrorPage({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <div className="space-y-3">
      <h1 className="text-lg font-semibold">Request failed</h1>
      <p className="text-destructive text-sm">{error.message}</p>
      <Button type="button" onClick={reset}>
        Retry
      </Button>
    </div>
  );
}
