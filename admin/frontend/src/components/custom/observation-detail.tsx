"use client";

import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { formatDuration, formatTokens } from "@/lib/trace/format";
import { sessionNodeId } from "@/lib/trace/to-observations";
import type { Observation, SpanNode } from "@/lib/trace/types";

import { ObservationTypeBadge } from "./observation-type-badge";

type DetailTab = "rendered" | "attributes" | "raw";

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

function FormattedBlock({ value }: { value: unknown }) {
  if (value === null || value === undefined) {
    return <p className="text-muted-foreground text-xs">none</p>;
  }
  if (typeof value === "string") {
    return <CodeBlock text={value} />;
  }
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

type ContributionRow = {
  index: number;
  fields: Record<string, string>;
};

function contributionsFromAttrs(attrs: Record<string, unknown>): ContributionRow[] {
  const byIndex = new Map<number, Record<string, string>>();
  for (const [key, value] of Object.entries(attrs)) {
    const match = /^contribution\.(\d+)\.(.+)$/.exec(key);
    if (!match) {
      continue;
    }
    const index = Number(match[1]);
    let row = byIndex.get(index);
    if (!row) {
      row = {};
      byIndex.set(index, row);
    }
    row[match[2]!] = String(value);
  }
  return [...byIndex.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([index, fields]) => ({ index, fields }));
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
  };
}

function PreviewFormatted({
  observation,
  sessionId,
}: {
  observation: SpanNode;
  sessionId: string;
}) {
  const isSession = observation.id === sessionNodeId(sessionId);
  const contributions = contributionsFromAttrs(observation.attributes);
  const isAssemble = observation.name === "kodama.context.assemble";

  return (
    <div className="space-y-4">
      {isSession ? (
        <dl className="grid grid-cols-[minmax(0,8rem)_1fr] gap-x-4 gap-y-1 text-xs">
          <dt className="text-muted-foreground">Presence</dt>
          <dd className="font-mono">{String(observation.attributes.presence_slug ?? "")}</dd>
          <dt className="text-muted-foreground">Role</dt>
          <dd className="font-mono">{String(observation.attributes.role ?? "")}</dd>
          <dt className="text-muted-foreground">Text mode</dt>
          <dd className="font-mono">{String(observation.attributes.text_mode ?? "")}</dd>
          <dt className="text-muted-foreground">Created</dt>
          <dd className="font-mono">{String(observation.attributes.created_at ?? "")}</dd>
          <dt className="text-muted-foreground">Ended</dt>
          <dd className="font-mono">{String(observation.attributes.ended_at ?? "")}</dd>
        </dl>
      ) : null}
      {isAssemble && contributions.length > 0 ? (
        <section>
          <h4 className="mb-1.5 text-xs font-medium">Contributions</h4>
          <table className="w-full text-left font-mono text-[11px]">
            <thead>
              <tr className="text-muted-foreground">
                <th className="py-1 pr-2 font-medium">#</th>
                <th className="py-1 pr-2 font-medium">name</th>
                <th className="py-1 pr-2 font-medium">used</th>
                <th className="py-1 font-medium">truncated</th>
              </tr>
            </thead>
            <tbody>
              {contributions.map((row) => (
                <tr key={row.index} className="border-t">
                  <td className="py-1 pr-2">{row.index}</td>
                  <td className="py-1 pr-2">{row.fields.name ?? ""}</td>
                  <td className="py-1 pr-2">{row.fields.used ?? ""}</td>
                  <td className="py-1">{row.fields.truncated ?? ""}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}
      {observation.input === null && observation.output === null && !isSession ? (
        <p className="text-muted-foreground text-xs">
          No input or output recorded on this span.
        </p>
      ) : null}
      {observation.input !== null ? (
        <section>
          <h4 className="mb-1.5 text-xs font-medium">Input</h4>
          <FormattedBlock value={observation.input} />
        </section>
      ) : null}
      {observation.output !== null ? (
        <section>
          <h4 className="mb-1.5 text-xs font-medium">Output</h4>
          <FormattedBlock value={observation.output} />
        </section>
      ) : null}
    </div>
  );
}

export function ObservationDetail({
  observation,
  sessionId,
}: {
  observation: SpanNode | null;
  sessionId: string;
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
          <span>{formatDuration(observation.duration_ns)}</span>
          <span>+{formatDuration(observation.start_offset_ns)}</span>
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
          if (value === "rendered" || value === "attributes" || value === "raw") {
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
          </TabsList>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto p-3">
          <TabsContent value="rendered" className="mt-0">
            <PreviewFormatted observation={observation} sessionId={sessionId} />
          </TabsContent>
          <TabsContent value="attributes" className="mt-0">
            <AttributeRows attributes={observation.attributes} />
          </TabsContent>
          <TabsContent value="raw" className="mt-0">
            <RawBlock value={logRecord(observation)} />
          </TabsContent>
        </div>
      </Tabs>
    </div>
  );
}
