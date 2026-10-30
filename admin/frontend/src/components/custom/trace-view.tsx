"use client";

import { useMemo, useState } from "react";

import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import type { EvalCaseLink } from "@/lib/api";
import type { GuardEvent } from "@/lib/guard-events";
import { flattenTree } from "@/lib/trace/flatten-tree";
import type { Forest, SpanNode } from "@/lib/trace/types";

import { EvalCaseRow } from "./eval-case-row";
import { GuardStrip } from "./guard-strip";
import { ObservationDetail } from "./observation-detail";
import { TraceTree } from "./trace-tree";

function sessionRootId(forest: Forest): string | null {
  for (const root of forest.roots) {
    if (root.name === "kodama.session") {
      return root.id;
    }
  }
  return forest.roots[0]?.id ?? null;
}

export function TraceView({
  sessionId,
  presenceSlug,
  evalCases,
  guardEvents,
  forest,
}: {
  sessionId: string;
  presenceSlug: string;
  evalCases: EvalCaseLink[];
  guardEvents: GuardEvent[];
  forest: Forest;
}) {
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const [selectedId, setSelectedId] = useState<string | null>(() => sessionRootId(forest));

  const rows = useMemo(
    () => flattenTree(forest.roots, collapsed),
    [forest.roots, collapsed],
  );
  const selected: SpanNode | null = selectedId ? (forest.byId.get(selectedId) ?? null) : null;

  function focusTurn(turnId: string) {
    let target: SpanNode | undefined;
    for (const node of forest.byId.values()) {
      if (node.turn_id !== turnId) {
        continue;
      }
      if (node.name === "kodama.turn" || node.attributes["kodama.operation"] === "turn") {
        target = node;
        break;
      }
    }
    if (!target) {
      return;
    }
    const selected = target;
    setSelectedId(selected.id);
    setCollapsed((current) => {
      const next = new Set(current);
      let parentId = selected.parent_observation_id;
      while (parentId) {
        next.delete(parentId);
        parentId = forest.byId.get(parentId)?.parent_observation_id ?? null;
      }
      return next;
    });
  }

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

  const empty = forest.roots.length === 0;

  return (
    <div className="flex h-full min-h-[32rem] min-w-0 flex-col gap-3">
      <div className="min-w-0">
        <h1 className="truncate font-mono text-lg font-semibold">{sessionId}</h1>
        <p className="text-muted-foreground truncate font-mono text-xs">
          {presenceSlug}
          {forest.traceId ? ` · ${forest.traceId}` : ""}
        </p>
        {evalCases.length > 0 ? (
          <ul className="mt-1 space-y-0.5">
            {evalCases.map((link) => (
              <EvalCaseRow key={`${link.run_id}/${link.case_id}`} link={link} onFocusTurn={focusTurn} />
            ))}
          </ul>
        ) : null}
        <GuardStrip events={guardEvents} onFocusTurn={focusTurn} />
      </div>

      <ResizablePanelGroup orientation="horizontal" className="min-h-0 flex-1 rounded-md border">
        <ResizablePanel defaultSize="42" minSize="22" className="min-h-0">
          {empty ? (
            <p className="text-muted-foreground p-4 text-sm">
              No spans for this session. It may predate session_traces.
            </p>
          ) : (
            <div className="h-full overflow-auto">
              <TraceTree
                rows={rows}
                selectedId={selectedId}
                collapsed={collapsed}
                onSelect={setSelectedId}
                onToggle={toggle}
              />
            </div>
          )}
        </ResizablePanel>
        <ResizableHandle withHandle />
        <ResizablePanel defaultSize="58" minSize="28" className="min-h-0">
          <ObservationDetail observation={selected} />
        </ResizablePanel>
      </ResizablePanelGroup>
    </div>
  );
}
