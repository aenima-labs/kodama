"use client";

import { Badge } from "@/components/ui/badge";
import type { ObservationType } from "@/lib/trace/types";
import { cn } from "@/lib/utils";

const TYPE_CLASS: Record<ObservationType, string> = {
  GENERATION: "border-chart-1/50 bg-chart-1/20 text-foreground",
  AGENT: "border-chart-2/50 bg-chart-2/25 text-foreground",
  TOOL: "border-chart-3/50 bg-chart-3/25 text-foreground",
  GUARDRAIL: "border-destructive/40 bg-destructive/10 text-destructive",
  STT: "border-chart-4/50 bg-chart-4/25 text-foreground",
  TTS: "border-chart-5/50 bg-chart-5/25 text-foreground",
  SPAN: "border-border bg-muted text-muted-foreground",
};

export const BAR_CLASS: Record<ObservationType, string> = {
  GENERATION: "bg-chart-1",
  AGENT: "bg-chart-2",
  TOOL: "bg-chart-3",
  GUARDRAIL: "bg-destructive",
  STT: "bg-chart-4",
  TTS: "bg-chart-5",
  SPAN: "bg-muted-foreground/50",
};

export function ObservationTypeBadge({
  type,
  className,
}: {
  type: ObservationType;
  className?: string;
}) {
  return (
    <Badge
      variant="outline"
      className={cn("font-mono text-[10px] tracking-tight", TYPE_CLASS[type], className)}
    >
      {type}
    </Badge>
  );
}
