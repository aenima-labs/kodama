"use client";

import { useState } from "react";
import Link from "next/link";

import { Badge } from "@/components/ui/badge";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { EvalCaseLink } from "@/lib/api";
import { exclusiveDurationNs, formatDuration, formatLatency, formatTokens } from "@/lib/trace/format";
import { renderedView } from "@/lib/trace/rendered";
import type { Observation, SpanNode } from "@/lib/trace/types";

import { ObservationTypeBadge } from "./observation-type-badge";
import { SpanRendered } from "./trace-span-render/span-rendered";

type DetailTab = "rendered" | "attributes" | "raw" | "scoring";

function SessionScores({ cases }: { cases: EvalCaseLink[] }) {
  if (cases.length === 0) {
    return <p className="text-muted-foreground text-xs">No eval scores for this session.</p>;
  }
  return (
    <ul className="space-y-2">
      {cases.map((link) => (
        <li key={`${link.run_id}/${link.case_id}`} className="flex items-center gap-2 font-mono text-xs">
          <Badge variant={link.passed ? "secondary" : "destructive"}>
            {link.passed ? "pass" : "fail"}
          </Badge>
          <Link href={`/presences/${link.presence_id}/evals/runs/${link.run_id}`} className="underline">
            {link.case_id}
          </Link>
          <span className="text-muted-foreground">{link.pack_id}</span>
        </li>
      ))}
    </ul>
  );
}

function jsonText(value: unknown): string {
  return JSON.stringify(value, null, 2);
}

function CodeBlock({ text }: { text: string }) {
  return (
    <pre className="bg-muted/40 overflow-x-auto rounded-md p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
      {text}
    </pre>
  );
}

function RawBlock({ value }: { value: unknown }) {
  return <CodeBlock text={jsonText(value)} />;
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
          <dd className="break-all">
            {typeof value === "object" ? jsonText(value) : String(value)}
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
  };
}

export function ObservationDetail({
  observation,
  sessionId,
  evalCases,
}: {
  observation: SpanNode | null;
  sessionId: string;
  evalCases: EvalCaseLink[];
}) {
  const [tab, setTab] = useState<DetailTab>("rendered");

  if (observation === null) {
    return (
      <p className="text-muted-foreground p-4 text-xs">
        Select a span to inspect its input and attributes.
      </p>
    );
  }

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
        value={tab}
        onValueChange={(value) => {
          if (value === "rendered" || value === "attributes" || value === "raw" || value === "scoring") {
            setTab(value);
          }
        }}
        className="flex min-h-0 flex-1 flex-col gap-0"
      >
        <div className="flex shrink-0 items-center border-b px-3 py-1.5">
          <TabsList>
            <TabsTrigger value="rendered">Rendered</TabsTrigger>
            <TabsTrigger value="attributes">Attributes</TabsTrigger>
            <TabsTrigger value="raw">Raw</TabsTrigger>
            <TabsTrigger value="scoring">Scoring</TabsTrigger>
          </TabsList>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto p-3">
          <TabsContent value="rendered" className="mt-0">
            <SpanRendered
              key={observation.id}
              view={renderedView(observation, sessionId)}
            />
          </TabsContent>
          <TabsContent value="attributes" className="mt-0">
            <AttributeRows attributes={observation.attributes} />
          </TabsContent>
          <TabsContent value="raw" className="mt-0">
            <RawBlock value={logRecord(observation)} />
          </TabsContent>
          <TabsContent value="scoring" className="mt-0">
            <SessionScores cases={evalCases} />
          </TabsContent>
        </div>
      </Tabs>
    </div>
  );
}
