"use client";

import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { exclusiveDurationNs, formatDuration, formatLatency, formatTokens } from "@/lib/trace/format";
import { renderedView } from "@/lib/trace/rendered";
import type { Observation, SpanNode } from "@/lib/trace/types";

import { ObservationTypeBadge } from "./observation-type-badge";
import { RawJson } from "./raw-json";
import { SpanRendered } from "./trace-span-render/span-rendered";
import { CopyButton } from "./trace-span-render/copy-button";

type DetailTab = "rendered" | "attributes" | "raw";

function RawBlock({ value }: { value: object }) {
  return (
    <div className="bg-muted/40 overflow-x-auto rounded-md p-3">
      <RawJson value={value} />
    </div>
  );
}

function RawScope({
  scope,
  onScope,
  value,
}: {
  scope: "span" | "tree";
  onScope: (value: "span" | "tree") => void;
  value: object;
}) {
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <ToggleGroup
          type="single"
          size="sm"
          variant="outline"
          spacing={0}
          value={scope}
          onValueChange={(next) => {
            if (next === "span" || next === "tree") {
              onScope(next);
            }
          }}
        >
          <ToggleGroupItem value="span">span</ToggleGroupItem>
          <ToggleGroupItem value="tree">with children</ToggleGroupItem>
        </ToggleGroup>
        <CopyButton text={JSON.stringify(value, null, 2)} />
      </div>
      <RawBlock value={value} />
    </div>
  );
}

function AttributeRows({ attributes }: { attributes: Record<string, unknown> }) {
  const entries = Object.entries(attributes).sort(([a], [b]) => a.localeCompare(b));
  if (entries.length === 0) {
    return <p className="text-muted-foreground text-xs">no attributes</p>;
  }
  return (
    <dl className="grid grid-cols-[minmax(0,14rem)_1fr] gap-x-4 gap-y-1 font-mono text-[11px]">
      {entries.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="text-muted-foreground truncate" title={key}>
            {key}
          </dt>
          <dd className="min-w-0 break-all">
            {value !== null && typeof value === "object" ? <RawJson value={value} /> : String(value)}
          </dd>
        </div>
      ))}
    </dl>
  );
}

function logRecord(node: SpanNode): Observation {
  return {
    id: node.id,
    trace_id: node.trace_id,
    parent_observation_id: node.parent_observation_id,
    parent_span_id: node.parent_span_id,
    type: node.type,
    name: node.name,
    start_offset_ns: node.start_offset_ns,
    duration_ns: node.duration_ns,
    attributes: node.attributes,
    input: node.input,
    output: node.output,
    model: node.model,
    provider: node.provider,
    input_tokens: node.input_tokens,
    output_tokens: node.output_tokens,
    ttft_ns: node.ttft_ns,
    turn_id: node.turn_id,
    events: node.events,
    turn_user: node.turn_user,
    turn_reply: node.turn_reply,
    pair_note: node.pair_note,
    status: node.status,
    error: node.error,
  };
}

type SpanDump = Observation & { children: SpanDump[] };

function spanTree(node: SpanNode): SpanDump {
  return {
    ...logRecord(node),
    children: node.children.map(spanTree),
  };
}

export function ObservationDetail({
  observation,
  sessionId,
}: {
  observation: SpanNode | null;
  sessionId: string;
}) {
  const [tab, setTab] = useState<DetailTab>("rendered");
  const [rawScope, setRawScope] = useState<"span" | "tree">("span");

  if (observation === null) {
    return (
      <p className="text-muted-foreground p-4 text-xs">
        Select a span to inspect its input and attributes.
      </p>
    );
  }

  const view = renderedView(observation, sessionId);
  const active: DetailTab = view.kind === "none" && tab === "rendered" ? "attributes" : tab;

  return (
    <div className="flex h-full min-w-0 flex-col">
      <div className="space-y-1.5 border-b p-3">
        <div className="flex flex-wrap items-center gap-2">
          <ObservationTypeBadge type={observation.type} />
          <span className="truncate font-mono text-xs font-medium">{observation.name}</span>
        </div>
        <div className="text-muted-foreground flex flex-wrap items-center gap-2 font-mono text-[10px]">
          <span>{formatLatency(observation.duration_ns, exclusiveDurationNs(observation))}</span>
          {observation.model ? (
            <Badge variant="outline" className="font-mono text-[10px]">
              {observation.model}
            </Badge>
          ) : null}
          {observation.provider ? <span>{observation.provider}</span> : null}
          {observation.input_tokens !== null || observation.output_tokens !== null ? (
            <span>{formatTokens(observation.input_tokens, observation.output_tokens)} tok</span>
          ) : null}
          {observation.ttft_ns !== null ? <span>TTFT {formatDuration(observation.ttft_ns)}</span> : null}
        </div>
      </div>

      <Tabs
        value={active}
        onValueChange={(value) => {
          if (value === "rendered" || value === "attributes" || value === "raw") {
            setTab(value);
          }
        }}
        className="flex min-h-0 flex-1 flex-col gap-0"
      >
        <div className="flex shrink-0 items-center border-b px-3 py-1.5">
          <TabsList>
            {view.kind === "none" ? null : <TabsTrigger value="rendered">Rendered</TabsTrigger>}
            <TabsTrigger value="attributes">Attributes</TabsTrigger>
            <TabsTrigger value="raw">Raw</TabsTrigger>
          </TabsList>
        </div>

        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {view.kind === "none" ? null : (
            <TabsContent value="rendered" className="mt-0 flex min-h-0 flex-1 flex-col overflow-hidden">
              <SpanRendered key={observation.id} view={view} />
            </TabsContent>
          )}
          <TabsContent value="attributes" className="mt-0 min-h-0 flex-1 overflow-y-auto p-3">
            <AttributeRows attributes={observation.attributes} />
          </TabsContent>
          <TabsContent value="raw" className="mt-0 min-h-0 flex-1 overflow-y-auto p-3">
            <RawScope
              scope={rawScope}
              onScope={(value) => setRawScope(value)}
              value={rawScope === "tree" ? spanTree(observation) : logRecord(observation)}
            />
          </TabsContent>
        </div>
      </Tabs>
    </div>
  );
}
