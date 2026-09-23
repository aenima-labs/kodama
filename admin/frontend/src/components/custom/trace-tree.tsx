"use client";

import { ChevronDown, ChevronRight } from "lucide-react";

import type { FlatNode } from "@/lib/trace/flatten-tree";
import { formatDuration, formatTokens } from "@/lib/trace/format";
import type { SpanNode } from "@/lib/trace/types";
import { cn } from "@/lib/utils";

import { ObservationTypeBadge } from "./observation-type-badge";
import { ROW_HEIGHT } from "./trace-rows";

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
      {rows.map(({ node, depth, isLastSibling }) => {
        const hasChildren = node.children.length > 0;
        const isCollapsed = collapsed.has(node.id);
        return (
          <div
            key={node.id}
            style={{ height: ROW_HEIGHT }}
            className={cn(
              "flex items-center gap-1.5 border-b border-transparent pr-2 text-xs",
              node.id === selectedId ? "bg-primary/10" : "hover:bg-muted/50",
            )}
          >
            <div
              className="flex h-full shrink-0 items-center"
              style={{ paddingLeft: depth * 14 }}
            >
              {hasChildren ? (
                <button
                  type="button"
                  aria-label={isCollapsed ? "Expand" : "Collapse"}
                  onClick={() => onToggle(node.id)}
                  className="text-muted-foreground hover:text-foreground p-0.5"
                >
                  {isCollapsed ? (
                    <ChevronRight className="size-3" />
                  ) : (
                    <ChevronDown className="size-3" />
                  )}
                </button>
              ) : (
                <span
                  aria-hidden
                  className={cn(
                    "text-muted-foreground/40 w-4 text-center font-mono text-[10px]",
                    depth === 0 && "opacity-0",
                  )}
                >
                  {isLastSibling ? "\u2514" : "\u251c"}
                </span>
              )}
            </div>
            <button
              type="button"
              onClick={() => onSelect(node.id)}
              className="flex min-w-0 flex-1 items-center gap-2 text-left"
            >
              <ObservationTypeBadge type={node.type} />
              <span className="truncate font-mono" title={node.name}>
                {node.name}
              </span>
            </button>
            <span className="text-muted-foreground shrink-0 font-mono text-[10px]">
              {node.type === "GENERATION" &&
              (node.input_tokens !== null || node.output_tokens !== null)
                ? formatTokens(node.input_tokens, node.output_tokens)
                : null}
            </span>
            <span className="shrink-0 font-mono text-[10px] tabular-nums">
              {formatDuration(node.duration_ns)}
            </span>
          </div>
        );
      })}
    </div>
  );
}
