"use client";

import { Suspense, useState } from "react";

import { Button } from "@/components/ui/button";
import type { ChatLine, RenderedView } from "@/lib/trace/rendered";

import { CatalogPromptBody } from "./catalog-prompt-body";
import { IoMessage } from "./io-message";
import { ToolCard, ToolDefCard } from "./tool-card";

export function SpanRendered({ view }: { view: RenderedView }) {
  switch (view.kind) {
    case "turn":
      return (
        <div className="flex flex-col gap-2">
          <IoMessage role="user" body={view.user} />
          <IoMessage role="assistant" body={view.reply} isOutput />
        </div>
      );
    case "generation":
      return <GenerationRendered view={view} />;
    case "tool":
      return <ToolCard call={view.call} />;
    case "guardrail":
      return (
        <div className="flex flex-col gap-3">
          <FieldList
            fields={[
              { label: "Gate", value: view.gate },
              { label: "KDL", value: view.kdlId },
              { label: "Side", value: view.side },
            ]}
          />
          <IoMessage role={view.side === "input" ? "user" : "assistant"} body={view.text} isOutput={view.side === "output"} />
        </div>
      );
    case "speech":
      return (
        <div className="flex flex-col gap-3">
          <FieldList
            fields={[
              { label: "Model", value: view.model },
              { label: "Characters", value: view.chars },
            ]}
          />
          <IoMessage role={view.mode === "stt" ? "user" : "assistant"} body={view.text} isOutput={view.mode === "tts"} />
        </div>
      );
    case "assemble":
      return <AssembleRendered view={view} />;
    case "provenance":
      return (
        <div className="flex flex-col gap-3">
          <FieldList
            fields={[
              {
                label: "Accepted",
                value: view.accepted === null ? "" : String(view.accepted),
              },
              { label: "Drop reason", value: view.dropReason },
            ]}
          />
          {view.pairNote !== "" ? (
            <p className="text-muted-foreground text-xs">{view.pairNote}</p>
          ) : null}
          {view.chunk !== "" ? <IoMessage role="assistant" body={view.chunk} isOutput /> : null}
        </div>
      );
    case "agent":
      return (
        <FieldList
          fields={[
            { label: "Name", value: view.name },
            { label: "Description", value: view.description },
          ]}
        />
      );
    case "session":
      return <FieldList fields={view.fields} />;
    case "fallback":
      return <FallbackRendered input={view.input} output={view.output} />;
  }
}

function GenerationRendered({
  view,
}: {
  view: Extract<RenderedView, { kind: "generation" }>;
}) {
  const [hideHistory, setHideHistory] = useState(false);
  const promptBadge = view.prompt
    ? [view.prompt.name, view.prompt.version].filter((s) => s !== "").join(" @ ")
    : "";
  const { system, rest } = splitLeadingSystem(view.visible);
  return (
    <div className="flex flex-col gap-2">
      {view.prompt ? (
        <IoMessage role="system" badge={promptBadge} copyText={promptBadge}>
          {view.prompt.catalogVersion !== null && view.prompt.name !== "" ? (
            <Suspense fallback={<p className="text-muted-foreground text-xs">Loading prompt…</p>}>
              <CatalogPromptBody name={view.prompt.name} version={view.prompt.catalogVersion} />
            </Suspense>
          ) : null}
        </IoMessage>
      ) : null}
      {view.history.length > 0 ? (
        <>
          {hideHistory ? null : view.history.map((line, i) => <ChatLineMessage key={`h-${i}`} line={line} />)}
          <Button
            type="button"
            variant="link"
            size="xs"
            className="text-muted-foreground h-4 w-fit px-1 pl-2"
            onClick={() => setHideHistory((current) => !current)}
          >
            {hideHistory ? "Show history" : "Hide history"}
          </Button>
        </>
      ) : null}
      {system.map((line, i) => (
        <ChatLineMessage key={`s-${i}`} line={line} />
      ))}
      {view.definitions.length > 0 ? (
        <div className="flex flex-col gap-1">
          <div className="text-sm font-bold capitalize">tools</div>
          <div className="flex flex-col gap-2">
            {view.definitions.map((def, i) => (
              <ToolDefCard key={`${def.name}:${i}`} def={def} />
            ))}
          </div>
        </div>
      ) : null}
      {rest.map((line, i) => (
        <ChatLineMessage key={`v-${i}`} line={line} />
      ))}
      {view.tools.length > 0 ? (
        <div className="flex flex-col gap-1">
          <div className="text-sm font-bold capitalize">assistant</div>
          <div className="flex flex-col gap-2">
            {view.tools.map((call) => (
              <ToolCard key={`${call.callId}:${call.name}:${call.number ?? 0}`} call={call} />
            ))}
          </div>
        </div>
      ) : null}
      {view.texts.map((chunk, i) => (
        <div key={`t-${i}`} className="flex flex-col gap-1">
          {chunk.dropReason !== "" ? (
            <p className="text-destructive text-xs">dropped: {chunk.dropReason}</p>
          ) : null}
          <IoMessage role="assistant" body={chunk.text} isOutput />
        </div>
      ))}
    </div>
  );
}

function ChatLineMessage({ line }: { line: ChatLine }) {
  return <IoMessage role={line.role} body={line.body} badge={line.badge} isOutput={line.isOutput} />;
}

function splitLeadingSystem(lines: ChatLine[]): { system: ChatLine[]; rest: ChatLine[] } {
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line === undefined || line.role !== "system" || line.isOutput) {
      break;
    }
    i += 1;
  }
  return { system: lines.slice(0, i), rest: lines.slice(i) };
}

function AssembleRendered({
  view,
}: {
  view: Extract<RenderedView, { kind: "assemble" }>;
}) {
  if (view.rows.length === 0 && view.documentChars === "") {
    return <p className="text-muted-foreground text-xs">No contributions recorded on this span.</p>;
  }
  return (
    <div className="space-y-3">
      {view.documentChars !== "" ? (
        <p className="font-mono text-xs">document_chars {view.documentChars}</p>
      ) : null}
      <table className="w-full text-left font-mono text-[11px]">
        <thead>
          <tr className="text-muted-foreground">
            <th className="py-1 pr-2 font-medium">#</th>
            <th className="py-1 pr-2 font-medium">name</th>
            {view.full ? (
              <>
                <th className="py-1 pr-2 font-medium">slot</th>
                <th className="py-1 pr-2 font-medium">priority</th>
                <th className="py-1 pr-2 font-medium">reserved</th>
                <th className="py-1 pr-2 font-medium">budget</th>
              </>
            ) : null}
            <th className="py-1 pr-2 font-medium">used</th>
            <th className="py-1 font-medium">truncated</th>
            {view.full ? <th className="py-1 pl-2 font-medium">sources</th> : null}
          </tr>
        </thead>
        <tbody>
          {view.rows.map((row) => (
            <tr key={row.index} className="border-t">
              <td className="py-1 pr-2">{row.index}</td>
              <td className="py-1 pr-2">{row.name}</td>
              {view.full ? (
                <>
                  <td className="py-1 pr-2">{row.slot}</td>
                  <td className="py-1 pr-2">{row.priority}</td>
                  <td className="py-1 pr-2">{row.reserved}</td>
                  <td className="py-1 pr-2">{row.budget}</td>
                </>
              ) : null}
              <td className="py-1 pr-2">{row.used}</td>
              <td className="py-1">{row.truncated}</td>
              {view.full ? <td className="py-1 pl-2">{row.sources}</td> : null}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function FallbackRendered({ input, output }: { input: unknown; output: unknown }) {
  if (input === null && output === null) {
    return (
      <p className="text-muted-foreground text-xs">No input or output recorded on this span.</p>
    );
  }
  return (
    <div className="space-y-4">
      {input !== null ? (
        <section>
          <h4 className="mb-1.5 text-xs font-medium">Input</h4>
          <FormattedBlock value={input} />
        </section>
      ) : null}
      {output !== null ? (
        <section>
          <h4 className="mb-1.5 text-xs font-medium">Output</h4>
          <FormattedBlock value={output} />
        </section>
      ) : null}
    </div>
  );
}

function FormattedBlock({ value }: { value: unknown }) {
  if (value === null || value === undefined) {
    return <p className="text-muted-foreground text-xs">none</p>;
  }
  const text = typeof value === "string" ? value : JSON.stringify(value, null, 2);
  return (
    <pre className="bg-muted/40 overflow-x-auto rounded-md p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
      {text}
    </pre>
  );
}

function FieldList({ fields }: { fields: { label: string; value: string }[] }) {
  const shown = fields.filter((field) => field.value !== "");
  if (shown.length === 0) {
    return <p className="text-muted-foreground text-xs">No fields recorded on this span.</p>;
  }
  return (
    <dl className="grid grid-cols-[minmax(0,8rem)_1fr] gap-x-4 gap-y-1 text-xs">
      {shown.map((field) => (
        <div key={field.label} className="contents">
          <dt className="text-muted-foreground">{field.label}</dt>
          <dd className="font-mono break-all">{field.value}</dd>
        </div>
      ))}
    </dl>
  );
}
