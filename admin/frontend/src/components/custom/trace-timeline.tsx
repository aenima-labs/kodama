"use client";

import { ChevronDown, ChevronRight, Maximize2, Scan } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { FlatNode } from "@/lib/trace/flatten-tree";
import { formatDuration } from "@/lib/trace/format";
import { ticksForView } from "@/lib/trace/ticks";
import { useMeasuredWidth } from "@/lib/trace/use-measured-width";
import type { SpanNode } from "@/lib/trace/types";
import {
  createViewTransform,
  type TimeSpan,
  traceSpaceOf,
} from "@/lib/trace/view-transform";
import { cn } from "@/lib/utils";

import { BAR_CLASS, ObservationTypeBadge } from "./observation-type-badge";
import { ROW_HEIGHT } from "./trace-rows";

const MIN_BAR_PX = 2;

export function TraceTimeline({
  rows,
  durationNs,
  view,
  selectedId,
  collapsed,
  onSelect,
  onToggle,
  onFit,
  onZoomToSelection,
}: {
  rows: FlatNode<SpanNode>[];
  durationNs: number;
  view: TimeSpan;
  selectedId: string | null;
  collapsed: Set<string>;
  onSelect: (id: string) => void;
  onToggle: (id: string) => void;
  onFit: () => void;
  onZoomToSelection: () => void;
}) {
  const { ref, width } = useMeasuredWidth<HTMLDivElement>();
  const space = traceSpaceOf(durationNs);
  const transform = createViewTransform(view, { width, height: 0 });
  const isZoomed = view.duration < space.duration;
  const ticks = ticksForView(view).map((tick) => ({
    ...tick,
    px: transform.toPx(tick.ns),
  }));

  return (
    <div className="flex h-full min-w-0 flex-col">
      <div className="flex items-center justify-between gap-2 px-2 py-1">
        <span className="text-muted-foreground font-mono text-[10px]">
          {isZoomed
            ? `${formatDuration(view.start)} \u2013 ${formatDuration(view.start + view.duration)} of ${formatDuration(space.duration)}`
            : formatDuration(space.duration)}
        </span>
        <div className="flex items-center gap-1">
          <Button
            size="sm"
            variant="ghost"
            className="h-6 px-2 text-[10px]"
            onClick={onZoomToSelection}
            disabled={selectedId === null}
            title="Frame the selected span"
          >
            <Scan className="mr-1 size-3" />
            Zoom to span
          </Button>
          <Button
            size="sm"
            variant="ghost"
            className="h-6 px-2 text-[10px]"
            onClick={onFit}
            disabled={!isZoomed}
            title="Fit the whole session"
          >
            <Maximize2 className="mr-1 size-3" />
            Fit
          </Button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-auto">
        <div className="flex min-w-0">
          <div className="w-64 shrink-0 border-r">
            <div className="h-4" />
            {rows.map(({ node, depth }) => {
              const hasChildren = node.children.length > 0;
              const isCollapsed = collapsed.has(node.id);
              return (
                <div
                  key={node.id}
                  style={{ height: ROW_HEIGHT }}
                  className={cn(
                    "flex items-center gap-1 pr-1 text-xs",
                    node.id === selectedId ? "bg-primary/10" : "hover:bg-muted/50",
                  )}
                >
                  <div
                    className="flex h-full shrink-0 items-center"
                    style={{ paddingLeft: depth * 10 }}
                  >
                    {hasChildren ? (
                      <button
                        type="button"
                        aria-label={isCollapsed ? "Expand" : "Collapse"}
                        onClick={() => onToggle(node.id)}
                        className="text-muted-foreground p-0.5"
                      >
                        {isCollapsed ? (
                          <ChevronRight className="size-3" />
                        ) : (
                          <ChevronDown className="size-3" />
                        )}
                      </button>
                    ) : (
                      <span className="w-4" />
                    )}
                  </div>
                  <button
                    type="button"
                    onClick={() => onSelect(node.id)}
                    className="flex min-w-0 flex-1 items-center gap-1 text-left"
                  >
                    <ObservationTypeBadge type={node.type} />
                    <span className="truncate font-mono text-[11px]" title={node.name}>
                      {node.name}
                    </span>
                  </button>
                </div>
              );
            })}
          </div>

          <div ref={ref} className="relative min-w-0 flex-1 overflow-hidden">
            <div className="text-muted-foreground relative h-4 font-mono text-[9px]">
              {ticks.map((tick, index) => (
                <span
                  key={tick.index}
                  className={cn(
                    "absolute top-0 whitespace-nowrap",
                    index === ticks.length - 1 && "-translate-x-full",
                  )}
                  style={{ left: tick.px }}
                >
                  {formatDuration(tick.ns)}
                </span>
              ))}
            </div>
            <div className="relative">
              {ticks.map((tick) => (
                <div
                  key={`grid-${tick.index}`}
                  aria-hidden
                  className="bg-border/40 absolute top-0 bottom-0 w-px"
                  style={{ left: tick.px }}
                />
              ))}
              {rows.map(({ node }) => {
                const startPx = transform.toPx(node.start_offset_ns);
                const rawWidth = node.duration_ns * transform.pxPerNs;
                const isSliver = rawWidth < MIN_BAR_PX;
                return (
                  <button
                    key={node.id}
                    type="button"
                    onClick={() => onSelect(node.id)}
                    style={{ height: ROW_HEIGHT }}
                    className={cn(
                      "relative block w-full",
                      node.id === selectedId ? "bg-primary/10" : "hover:bg-muted/50",
                    )}
                    title={`${node.name} \u00b7 ${formatDuration(node.duration_ns)}`}
                  >
                    <span
                      className={cn(
                        "absolute top-1/2 -translate-y-1/2 rounded-sm",
                        BAR_CLASS[node.type],
                        isSliver ? "h-3 w-0.5 rounded-none" : "h-2.5",
                      )}
                      style={{
                        left: Math.max(startPx, 0),
                        width: isSliver ? undefined : Math.max(rawWidth, MIN_BAR_PX),
                      }}
                    />
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
