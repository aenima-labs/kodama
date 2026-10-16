"use client";

import type { LucideIcon } from "lucide-react";
import {
  Bot,
  Fan,
  Mic,
  MoveHorizontal,
  ShieldCheck,
  Tags,
  Volume2,
  Wrench,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import type { ObservationType } from "@/lib/trace/types";
import { cn } from "@/lib/utils";

const TYPE_CLASS: Record<ObservationType, string> = {
  GENERATION: "border-chart-1/50 bg-chart-1/20 text-foreground",
  AGENT: "border-chart-2/50 bg-chart-2/25 text-foreground",
  TOOL: "border-chart-3/50 bg-chart-3/25 text-foreground",
  GUARDRAIL: "border-destructive/40 bg-destructive/10 text-destructive",
  CLASSIFIER: "border-primary/40 bg-primary/10 text-foreground",
  STT: "border-chart-4/50 bg-chart-4/25 text-foreground",
  TTS: "border-chart-5/50 bg-chart-5/25 text-foreground",
  SPAN: "border-border bg-muted text-muted-foreground",
};

const TYPE_ICON: Record<ObservationType, LucideIcon> = {
  GENERATION: Fan,
  AGENT: Bot,
  TOOL: Wrench,
  GUARDRAIL: ShieldCheck,
  CLASSIFIER: Tags,
  STT: Mic,
  TTS: Volume2,
  SPAN: MoveHorizontal,
};

const ICON_CLASS: Record<ObservationType, string> = {
  GENERATION: "text-chart-1",
  AGENT: "text-chart-2",
  TOOL: "text-chart-3",
  GUARDRAIL: "text-destructive",
  CLASSIFIER: "text-primary",
  STT: "text-chart-4",
  TTS: "text-chart-5",
  SPAN: "text-muted-foreground",
};

export const BAR_CLASS: Record<ObservationType, string> = {
  GENERATION: "bg-chart-1",
  AGENT: "bg-chart-2",
  TOOL: "bg-chart-3",
  GUARDRAIL: "bg-destructive",
  CLASSIFIER: "bg-primary",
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

export function ObservationTypeIcon({
  type,
  className,
}: {
  type: ObservationType;
  className?: string;
}) {
  const Icon = TYPE_ICON[type];
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          aria-label={type}
          className={cn("inline-flex", ICON_CLASS[type], className)}
        >
          <Icon className="size-3" />
        </span>
      </TooltipTrigger>
      <TooltipContent side="top" sideOffset={4}>
        {type}
      </TooltipContent>
    </Tooltip>
  );
}
