"use client";

import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import type { ChatLine, ErrorView, RenderedView, ToolDefView } from "@/lib/trace/rendered";

import { RawJson } from "../raw-json";
import { IoMessage } from "./io-message";
import { ToolCard, ToolDefCard } from "./tool-card";

export function SpanRendered({ view }: { view: RenderedView }) {
  if (view.kind === "generation") {
    return <GenerationRendered view={view} />;
  }
  if (view.kind === "content") {
    return (
      <div className="h-full overflow-y-auto p-3">
        <ContentRendered view={view} />
      </div>
    );
  }
  return <div className="h-full overflow-y-auto p-3">{renderRest(view)}</div>;
}

function renderRest(view: Exclude<RenderedView, { kind: "generation" } | { kind: "content" }>): ReactNode {
  switch (view.kind) {
    case "none":
      return null;
    case "turn":
      return (
        <div className="flex flex-col gap-2">
          <IoMessage role="user" body={view.user} />
          <IoMessage role="assistant" body={view.reply} isOutput />
        </div>
      );
    case "fallback":
      return <FallbackRendered input={view.input} output={view.output} error={view.error} />;
  }
}

function ContentRendered({
  view,
}: {
  view: Extract<RenderedView, { kind: "content" }>;
}) {
  return (
    <div className="flex flex-col gap-4">
      <ErrorBlock error={view.error} />
      <JsonList title="Prompts" items={view.prompts} />
      <JsonList title="Messages" items={view.messages} />
      <JsonList title="Tools" items={view.tools} />
      <section>
        <h4 className="mb-1.5 text-xs font-medium">Output</h4>
        <FormattedBlock value={view.output} />
      </section>
    </div>
  );
}

function JsonList({ title, items }: { title: string; items: unknown[] }) {
  return (
    <section>
      <h4 className="mb-1.5 text-xs font-medium">{title}</h4>
      {items.length === 0 ? (
        <p className="text-muted-foreground text-xs">none</p>
      ) : (
        <div className="flex flex-col gap-2">
          {items.map((item, i) => (
            <FormattedBlock key={i} value={item} />
          ))}
        </div>
      )}
    </section>
  );
}

function GenerationRendered({
  view,
}: {
  view: Extract<RenderedView, { kind: "generation" }>;
}) {
  const { system, rest } = splitLeadingSystem(view.visible);
  return (
    <div className="h-full overflow-y-auto">
      <div className="flex flex-col gap-2 p-3">
        <ErrorBlock error={view.error} />
        {system.map((line, i) => (
          <ChatLineMessage key={`s-${i}`} line={line} />
        ))}
        {view.definitions.length > 0 ? <ToolDefinitions definitions={view.definitions} /> : null}
        {rest.map((line, i) => (
          <ChatLineMessage key={`v-${i}`} line={line} />
        ))}
      </div>
    </div>
  );
}

function ToolDefinitions({ definitions }: { definitions: ToolDefView[] }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-2">
        <div className="text-sm font-bold capitalize">tools</div>
        <Button
          type="button"
          variant="link"
          size="xs"
          className="text-muted-foreground h-4 w-fit px-1"
          onClick={() => setOpen((current) => !current)}
        >
          {open ? "Hide descriptions" : "Show descriptions"}
        </Button>
      </div>
      {open ? (
        <div className="flex flex-col gap-2">
          {definitions.map((def, i) => (
            <ToolDefCard key={`${def.name}:${i}`} def={def} />
          ))}
        </div>
      ) : (
        <ul className="flex flex-col">
          {definitions.map((def, i) => (
            <li key={`${def.name}:${i}`} className="text-foreground font-mono text-xs">
              {def.name}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function ChatLineMessage({ line }: { line: ChatLine }) {
  if (line.call) {
    return <ToolCard call={line.call} />;
  }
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

function FallbackRendered({
  input,
  output,
  error,
}: {
  input: unknown;
  output: unknown;
  error: ErrorView | undefined;
}) {
  const shown = errorShown(error);
  if (input === null && output === null && !shown) {
    return (
      <p className="text-muted-foreground text-xs">No input or output recorded on this span.</p>
    );
  }
  return (
    <div className="space-y-4">
      <ErrorBlock error={error} />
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
  if (typeof value === "object") {
    return (
      <div className="bg-muted/40 overflow-x-auto rounded-md p-3">
        <RawJson value={value} />
      </div>
    );
  }
  return (
    <pre className="bg-muted/40 overflow-x-auto rounded-md p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
      {String(value)}
    </pre>
  );
}

function ErrorBlock({ error }: { error: ErrorView | undefined }) {
  if (!errorShown(error) || error === undefined) {
    return null;
  }
  const fields = [
    { label: "Message", value: error.message },
    { label: "Type", value: error.type },
    { label: "Parameter", value: error.param },
    { label: "Code", value: error.code },
  ].filter((field) => field.value !== "");
  return (
    <section className="border-destructive/40 bg-destructive/5 space-y-1.5 rounded-md border p-2">
      <h4 className="text-destructive text-xs font-medium">Error</h4>
      {fields.length > 0 ? (
        <dl className="grid grid-cols-[minmax(0,8rem)_1fr] gap-x-4 gap-y-1 text-xs">
          {fields.map((field) => (
            <div key={field.label} className="contents">
              <dt className="text-muted-foreground">{field.label}</dt>
              <dd className="font-mono break-all">{field.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
      {error.statusMessage !== "" ? (
        <p className="text-destructive text-xs">{error.statusMessage}</p>
      ) : null}
      {error.stack !== "" ? (
        <details>
          <summary className="text-muted-foreground cursor-pointer text-xs">more info</summary>
          <pre className="mt-1 overflow-x-auto font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
            {error.stack}
          </pre>
        </details>
      ) : null}
    </section>
  );
}

function errorShown(error: ErrorView | undefined): boolean {
  if (error === undefined) {
    return false;
  }
  return (
    error.message !== "" ||
    error.type !== "" ||
    error.param !== "" ||
    error.code !== "" ||
    error.statusMessage !== "" ||
    error.stack !== ""
  );
}

