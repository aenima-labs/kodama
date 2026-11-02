"use client";

import { useState } from "react";
import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";

export function CopyButton({ text }: { text: string }) {
  const [error, setError] = useState("");

  return (
    <span className="inline-flex min-w-0 items-center gap-1">
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className="text-muted-foreground hover:text-foreground"
        title="Copy to clipboard"
        onClick={() => {
          void navigator.clipboard.writeText(text).then(
            () => setError(""),
            (err: unknown) => {
              setError(err instanceof Error ? err.message : String(err));
            },
          );
        }}
      >
        <Copy className="h-3 w-3" />
      </Button>
      {error !== "" ? <span className="text-destructive truncate text-[10px]">{error}</span> : null}
    </span>
  );
}
