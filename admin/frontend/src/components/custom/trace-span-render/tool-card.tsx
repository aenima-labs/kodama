import { Wrench } from "lucide-react";

import type { ToolCallView, ToolDefView } from "@/lib/trace/rendered";

import { CopyButton } from "./copy-button";
import { KvTable } from "./kv-table";
import { ParameterDefinition } from "./parameter-definition";

export function ToolCard({ call }: { call: ToolCallView }) {
  const copyText = JSON.stringify(
    { name: call.name, call_id: call.callId, arguments: call.args, response: call.result },
    null,
    2,
  );
  return (
    <div className="w-full border-t bg-muted px-2 py-2">
      <div className="flex w-full items-center justify-between gap-2 py-1">
        <div className="flex min-w-0 items-center gap-2">
          <Wrench className="text-muted-foreground h-3.5 w-3.5 shrink-0" />
          <span className="text-foreground font-mono text-xs font-bold">
            {call.number !== null ? <span className="mr-1">{call.number}.</span> : null}
            {call.name}
          </span>
        </div>
        <div className="flex min-w-0 items-center gap-1">
          {call.callId !== "" ? (
            <span className="text-muted-foreground truncate font-mono text-xs">{call.callId}</span>
          ) : null}
          <CopyButton text={copyText} />
        </div>
      </div>
      {call.missing ? (
        <p className="text-muted-foreground py-2 text-xs">
          Arguments and result were not recorded on this span.
        </p>
      ) : (
        <>
          <div className="py-2">
            <div className="text-muted-foreground mb-1.5 text-xs font-bold">Arguments</div>
            <KvTable value={call.args} />
          </div>
          <div className="py-2">
            <div className="text-muted-foreground mb-1.5 text-xs font-bold">Response</div>
            <KvTable value={call.result} />
          </div>
        </>
      )}
    </div>
  );
}

export function ToolDefCard({ def }: { def: ToolDefView }) {
  const copyText = JSON.stringify(
    { name: def.name, description: def.description, parameters: def.parameters },
    null,
    2,
  );
  return (
    <div className="w-full border-t bg-muted px-2 py-2">
      <div className="flex w-full items-center justify-between gap-2 py-1">
        <div className="flex min-w-0 items-center gap-2">
          <Wrench className="text-muted-foreground h-3.5 w-3.5 shrink-0" />
          <span className="text-foreground font-mono text-xs font-bold">{def.name}</span>
        </div>
        <CopyButton text={copyText} />
      </div>
      {def.description !== "" ? (
        <p className="text-muted-foreground py-2 text-xs whitespace-pre-wrap">{def.description}</p>
      ) : null}
      {def.parameters !== null ? (
        <div className="py-2">
          <div className="text-muted-foreground mb-1.5 text-xs font-bold">Parameters</div>
          <ParameterDefinition value={def.parameters} />
        </div>
      ) : null}
    </div>
  );
}
