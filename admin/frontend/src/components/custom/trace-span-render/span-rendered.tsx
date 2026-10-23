"use client";

import { Suspense, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import type { ChatLine, ErrorView, RenderedView, SourceRow, ToolDefView } from "@/lib/trace/rendered";

import { RawJson } from "../raw-json";
import { CatalogPromptBody } from "./catalog-prompt-body";
import { IoMessage } from "./io-message";
import { ToolCard, ToolDefCard } from "./tool-card";

export function SpanRendered({ view }: { view: RenderedView }) {
  if (view.kind === "generation") {
    return <GenerationRendered view={view} />;
  }
  return <div className="h-full overflow-y-auto p-3">{renderRest(view)}</div>;
}

function renderRest(view: Exclude<RenderedView, { kind: "generation" }>): ReactNode {
  switch (view.kind) {
    case "turn":
      return (
        <div className="flex flex-col gap-2">
          <IoMessage role="user" body={view.user} />
          <IoMessage role="assistant" body={view.reply} isOutput />
        </div>
      );
    case "tool":
      return <ToolCard call={view.call} />;
    case "guardrail":
      return (
        <div className="flex flex-col gap-3">
          <ErrorBlock error={view.error} />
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
      return <FallbackRendered input={view.input} output={view.output} error={view.error} />;
  }
}

type OpenText = { key: string; title: string; text: string };

function GenerationRendered({
  view,
}: {
  view: Extract<RenderedView, { kind: "generation" }>;
}) {
  const [hideHistory, setHideHistory] = useState(false);
  const [open, setOpen] = useState<OpenText | null>(null);
  const promptBadge = view.prompt
    ? [view.prompt.name, view.prompt.version].filter((s) => s !== "").join(" @ ")
    : "";
  const { system, rest } = splitLeadingSystem(view.visible);
  const main = (
    <div className="flex flex-col gap-2 p-3">
      <ErrorBlock error={view.error} />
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
          {hideHistory ? null : view.history.map((line, i) => (
            <ChatLineMessage key={`h-${i}`} line={line} openKey={open?.key ?? ""} onOpen={setOpen} />
          ))}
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
        <ChatLineMessage key={`s-${i}`} line={line} openKey={open?.key ?? ""} onOpen={setOpen} />
      ))}
      {view.definitions.length > 0 ? <ToolDefinitions definitions={view.definitions} /> : null}
      {rest.map((line, i) => (
        <ChatLineMessage key={`v-${i}`} line={line} openKey={open?.key ?? ""} onOpen={setOpen} />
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
  return (
    <ResizablePanelGroup key={open ? "split" : "full"} orientation="vertical" className="h-full min-h-0">
      <ResizablePanel defaultSize={open ? "62" : "100"} minSize="25">
        <div className="h-full overflow-y-auto">{main}</div>
      </ResizablePanel>
      {open ? (
        <>
          <ResizableHandle withHandle />
          <ResizablePanel defaultSize="38" minSize="16">
            <div className="flex h-full min-h-0 flex-col border-t">
              <div className="flex items-center justify-between gap-2 px-3 py-1">
                <span className="truncate font-mono text-xs">{open.title}</span>
                <Button
                  type="button"
                  variant="link"
                  size="xs"
                  className="text-muted-foreground h-4 px-1"
                  onClick={() => setOpen(null)}
                >
                  Close
                </Button>
              </div>
              <pre className="min-h-0 flex-1 overflow-auto px-3 pb-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
                {open.text}
              </pre>
            </div>
          </ResizablePanel>
        </>
      ) : null}
    </ResizablePanelGroup>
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

function ChatLineMessage({
  line,
  openKey,
  onOpen,
}: {
  line: ChatLine;
  openKey: string;
  onOpen: (next: OpenText | null) => void;
}) {
  const slots = line.sources && line.sources.length > 0 ? workingMemorySlots(line.body) : {};
  return (
    <div className="flex flex-col gap-1">
      {line.sources && line.sources.length > 0 ? (
        <SourceLines rows={line.sources} slots={slots} openKey={openKey} onOpen={onOpen} />
      ) : null}
      {line.note ? <p className="text-muted-foreground text-xs whitespace-pre-wrap">{line.note}</p> : null}
      <IoMessage role={line.role} body={line.body} badge={line.badge} isOutput={line.isOutput} />
    </div>
  );
}

function sourceLine(row: SourceRow): string {
  const parts = [row.slot, row.field];
  if (row.source) {
    parts.push(row.source);
  }
  const measure: string[] = [];
  if (row.chars > 0) {
    measure.push(String(row.chars));
  }
  if (row.cap > 0) {
    measure.push(`cap ${row.cap}`);
  }
  if (row.kept > 0) {
    measure.push(`kept ${row.kept}`);
  }
  if (measure.length > 0) {
    parts.push(measure.join(" "));
  }
  if (row.note) {
    parts.push(row.note);
  }
  return parts.join("  ");
}

const textFields = new Set(["identity", "current", "life_overview", "kodama_current", "recap", "donor_name"]);

function SourceLines({
  rows,
  slots,
  openKey,
  onOpen,
}: {
  rows: SourceRow[];
  slots: Record<string, string>;
  openKey: string;
  onOpen: (next: OpenText | null) => void;
}) {
  return (
    <div className="flex flex-col">
      {rows.map((row, i) => {
        const opened = textForRow(row, slots);
        const label = sourceLine(row);
        const key = `${row.slot}:${row.field}:${i}`;
        if (opened === null) {
          return (
            <p key={key} className="text-muted-foreground font-mono text-xs">
              {label}
            </p>
          );
        }
        const selected = openKey === key;
        return (
          <button
            key={key}
            type="button"
            className={`text-left font-mono text-xs ${selected ? "text-foreground underline" : "text-muted-foreground hover:text-foreground"}`}
            onClick={() => onOpen(selected ? null : { key, title: opened.title, text: opened.text })}
          >
            {label}
          </button>
        );
      })}
    </div>
  );
}

function textForRow(row: SourceRow, slots: Record<string, string>): { title: string; text: string } | null {
  const title = `${row.slot} ${row.field}`;
  if (row.text !== "") {
    return { title, text: row.text };
  }
  if (row.note === "page missing" || row.note === "no listener") {
    return null;
  }
  if (row.field === "donor_name" && row.note !== "") {
    return { title, text: row.note };
  }
  if (!textFields.has(row.field)) {
    return null;
  }
  const slot = slots[row.slot];
  if (slot === undefined || slot === "") {
    return null;
  }
  return { title: row.slot, text: slot };
}

function workingMemorySlots(body: string): Record<string, string> {
  const lines = body.split("\n");
  const slots: Record<string, string> = {};
  let i = lines[0]?.startsWith("# kodama-working-memory") ? 1 : 0;
  while (i < lines.length) {
    const line = lines[i] ?? "";
    const head = /^([A-Za-z0-9_]+):\s*(.*)$/.exec(line);
    if (head === null || line.startsWith(" ")) {
      i += 1;
      continue;
    }
    const key = head[1] ?? "";
    const rest = head[2] ?? "";
    if (rest === "|" || rest === "|-" || rest === ">" || rest === ">-") {
      i += 1;
      const block: string[] = [];
      let indent = -1;
      while (i < lines.length) {
        const next = lines[i] ?? "";
        if (next === "") {
          block.push("");
          i += 1;
          continue;
        }
        const spaces = /^( +)/.exec(next);
        if (spaces === null) {
          break;
        }
        if (indent < 0) {
          indent = spaces[1]?.length ?? 0;
        }
        if (indent > 0 && !next.startsWith(" ".repeat(indent))) {
          break;
        }
        block.push(next.slice(indent));
        i += 1;
      }
      while (block.length > 0 && block[block.length - 1] === "") {
        block.pop();
      }
      slots[key] = block.join("\n");
      continue;
    }
    slots[key] = unquoteYaml(rest);
    i += 1;
  }
  return slots;
}

function unquoteYaml(value: string): string {
  if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) {
    try {
      const parsed: unknown = JSON.parse(value);
      if (typeof parsed === "string") {
        return parsed;
      }
    } catch {
      return value.slice(1, -1);
    }
  }
  if (value.length >= 2 && value.startsWith("'") && value.endsWith("'")) {
    return value.slice(1, -1);
  }
  return value;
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
