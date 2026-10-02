"use client";

import { useMemo, useState } from "react";
import Link from "next/link";

import { Badge } from "@/components/ui/badge";
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { EvalCaseLink } from "@/lib/api";
import { flattenTree } from "@/lib/trace/flatten-tree";
import { sessionNodeId } from "@/lib/trace/to-observations";
import type { Forest, SpanNode } from "@/lib/trace/types";
import { fitView, traceSpaceOf, zoomToSpan, type TimeSpan } from "@/lib/trace/view-transform";

import { ObservationDetail } from "./observation-detail";
import { TraceTimeline } from "./trace-timeline";
import { TraceTree } from "./trace-tree";

type Mode = "tree" | "timeline";

export function TraceView({
  sessionId,
  presenceSlug,
  evalCases,
  forest,
}: {
  sessionId: string;
  presenceSlug: string;
  evalCases: EvalCaseLink[];
  forest: Forest;
}) {
  const [mode, setMode] = useState<Mode>("tree");
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const [selectedId, setSelectedId] = useState<string | null>(() =>
    forest.roots.length > 0 ? sessionNodeId(sessionId) : null,
  );
  const [view, setView] = useState<TimeSpan>(() => fitView(traceSpaceOf(forest.durationNs)));

  const rows = useMemo(
    () => flattenTree(forest.roots, collapsed),
    [forest.roots, collapsed],
  );
  const selected: SpanNode | null = selectedId ? (forest.byId.get(selectedId) ?? null) : null;

  function toggle(id: string) {
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  }

  function select(id: string) {
    setSelectedId(id);
  }

  const empty = forest.roots.length === 0;

  return (
    <div className="flex h-full min-h-[32rem] min-w-0 flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <h1 className="truncate font-mono text-lg font-semibold">{sessionId}</h1>
          <p className="text-muted-foreground truncate font-mono text-xs">
            {presenceSlug}
            {forest.traceId ? ` · ${forest.traceId}` : ""}
          </p>
          {evalCases.length > 0 ? (
            <ul className="mt-1 space-y-0.5">
              {evalCases.map((link) => (
                <li
                  key={`${link.run_id}/${link.case_id}`}
                  className="flex items-center gap-2 font-mono text-xs"
                >
                  <Badge variant={link.passed ? "secondary" : "destructive"}>
                    {link.passed ? "pass" : "fail"}
                  </Badge>
                  <Link
                    href={`/presences/${link.presence_id}/runs/${link.run_id}`}
                    className="underline"
                  >
                    {link.case_id}
                  </Link>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
        <ToggleGroup
          type="single"
          variant="outline"
          size="sm"
          value={mode}
          onValueChange={(value) => {
            if (value === "tree" || value === "timeline") {
              setMode(value);
            }
          }}
        >
          <ToggleGroupItem value="tree">Tree</ToggleGroupItem>
          <ToggleGroupItem value="timeline">Timeline</ToggleGroupItem>
        </ToggleGroup>
      </div>

      <ResizablePanelGroup orientation="horizontal" className="min-h-0 flex-1 rounded-md border">
        <ResizablePanel defaultSize="42" minSize="22" className="min-h-0">
          {empty ? (
            <p className="text-muted-foreground p-4 text-sm">
              No spans for this session. It may predate session_traces.
            </p>
          ) : mode === "tree" ? (
            <div className="h-full overflow-auto">
              <TraceTree
                rows={rows}
                selectedId={selectedId}
                collapsed={collapsed}
                onSelect={select}
                onToggle={toggle}
              />
            </div>
          ) : (
            <TraceTimeline
              rows={rows}
              durationNs={forest.durationNs}
              view={view}
              selectedId={selectedId}
              collapsed={collapsed}
              onSelect={select}
              onToggle={toggle}
              onFit={() => setView(fitView(traceSpaceOf(forest.durationNs)))}
              onZoomToSelection={() => {
                if (!selected) {
                  return;
                }
                setView(
                  zoomToSpan(
                    { start: selected.start_offset_ns, duration: selected.duration_ns },
                    traceSpaceOf(forest.durationNs),
                  ),
                );
              }}
            />
          )}
        </ResizablePanel>
        <ResizableHandle withHandle />
        <ResizablePanel defaultSize="58" minSize="28" className="min-h-0">
          <ObservationDetail observation={selected} sessionId={sessionId} evalCases={evalCases} />
        </ResizablePanel>
      </ResizablePanelGroup>
    </div>
  );
}
