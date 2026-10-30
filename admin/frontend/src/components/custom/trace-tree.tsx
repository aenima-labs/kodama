"use client";

import { ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { FlatNode } from "@/lib/trace/flatten-tree";
import { exclusiveDurationNs, formatLatency, formatTokens } from "@/lib/trace/format";
import type { SpanNode } from "@/lib/trace/types";
import { cn } from "@/lib/utils";

import { GuardBadge } from "./guard-strip";
import { ObservationTypeIcon } from "./observation-type-badge";
import { ROW_HEIGHT } from "./trace-rows";

const RAIL = "bg-muted-foreground/40";

function spanFailed(node: SpanNode): boolean {
  return node.status?.code === "error" || node.error != null;
}

function descendantFailed(node: SpanNode): boolean {
  return node.children.some((child) => spanFailed(child) || descendantFailed(child));
}

export function TraceTree({
  rows,
  selectedId,
  collapsed,
  onSelect,
  onToggle,
}: {
  rows: FlatNode<SpanNode>[];
  selectedId: string | null;
  collapsed: Set<string>;
  onSelect: (id: string) => void;
  onToggle: (id: string) => void;
}) {
  return (
    <div className="min-w-0">
      {rows.map(({ node, depth, treeLines, isLastSibling }) => {
        const hasChildren = node.children.length > 0;
        const isCollapsed = collapsed.has(node.id);
        const isSelected = node.id === selectedId;
        const failed = spanFailed(node);
        const hiddenFailure = isCollapsed && descendantFailed(node);
        return (
          <div
            key={node.id}
            style={{ height: ROW_HEIGHT }}
            className={cn(
              "group relative flex w-full cursor-pointer text-xs",
              isSelected ? "bg-primary/10" : "hover:bg-muted/50",
            )}
            onClick={() => onSelect(node.id)}
          >
            <div className="flex h-full w-full pl-2">
              {depth > 0 ? (
                <div className="flex h-full shrink-0">
                  {Array.from({ length: Math.max(0, depth - 1) }, (_, i) => (
                    <div key={i} className="relative w-5">
                      {treeLines[i] ? (
                        <div className={cn(RAIL, "absolute top-0 bottom-0 left-3 w-px")} />
                      ) : null}
                    </div>
                  ))}
                </div>
              ) : null}

              {depth > 0 ? (
                <div className="relative h-full w-5 shrink-0">
                  <div
                    className={cn(
                      RAIL,
                      "absolute top-0 left-3 w-px",
                      isLastSibling ? "h-3" : "bottom-3",
                    )}
                  />
                  {isLastSibling ? null : (
                    <div className={cn(RAIL, "absolute top-3 bottom-0 left-3 w-px")} />
                  )}
                  <div className={cn(RAIL, "absolute top-3 left-3 h-px w-2")} />
                </div>
              ) : null}

              <div className="relative flex w-6 shrink-0 flex-col py-1.5">
                <div
                  className={cn(
                    "relative z-10 flex h-4 items-center justify-center",
                    isSelected
                      ? "bg-primary/10"
                      : "bg-background group-hover:bg-muted/50",
                  )}
                >
                  <ObservationTypeIcon type={node.type} />
                </div>
                {hasChildren && !isCollapsed ? (
                  <div className={cn(RAIL, "absolute top-3 bottom-0 left-1/2 w-px")} />
                ) : null}
              </div>

              <div className="flex min-w-0 flex-1 items-center gap-2 pr-1">
                <span
                  className={cn("truncate font-mono", failed && "text-destructive")}
                  title={node.name}
                >
                  {node.name}
                </span>
                {node.name === "kodama.provenance" ? (
                  <span className="text-muted-foreground shrink-0 text-[10px]">removal candidate</span>
                ) : null}
                <SpanGuardBadge node={node} />
                {hiddenFailure && !failed ? (
                  <span className="text-destructive shrink-0 text-[10px]">error</span>
                ) : null}
                <span className="text-muted-foreground ml-auto shrink-0 font-mono text-[10px]">
                  {node.type === "GENERATION" &&
                  (node.input_tokens !== null || node.output_tokens !== null)
                    ? formatTokens(node.input_tokens, node.output_tokens)
                    : null}
                </span>
                <span className="shrink-0 font-mono text-[10px] tabular-nums">
                  {formatLatency(node.duration_ns, exclusiveDurationNs(node))}
                </span>
              </div>

              {hasChildren ? (
                <div className="flex items-center justify-end py-1 pr-1">
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    aria-expanded={!isCollapsed}
                    aria-label={isCollapsed ? "Expand" : "Collapse"}
                    onClick={(event) => {
                      event.stopPropagation();
                      onToggle(node.id);
                    }}
                  >
                    <span
                      className={cn(
                        "inline-flex transition-transform duration-200",
                        isCollapsed ? "rotate-0" : "rotate-90",
                      )}
                    >
                      <ChevronRight className="size-3.5" />
                    </span>
                  </Button>
                </div>
              ) : null}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function SpanGuardBadge({ node }: { node: SpanNode }) {
  const kdlId = node.attributes["kodama.kdl_id"];
  if (node.attributes["kodama.operation"] !== "guardrail" || typeof kdlId !== "string" || kdlId === "") {
    return null;
  }
  const text = (key: string) => {
    const value = node.attributes[key];
    return typeof value === "string" ? value : "";
  };
  const escalation = text("kodama.gate.escalation");
  return (
    <span className="shrink-0 scale-90">
      <GuardBadge
        event={{
          kdlId,
          topic: text("kodama.gate.topic"),
          escalation: escalation === "warning" || escalation === "flagged" ? escalation : "",
          output: text("kodama.gate.output"),
        }}
      />
    </span>
  );
}
