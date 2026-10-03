import { boolAttr, strAttr } from "./classify";
import { sessionNodeId } from "./to-observations";
import type { LoopEvent, Observation } from "./types";

export type ToolCallView = {
  number: number | null;
  name: string;
  callId: string;
  args: Record<string, unknown> | null;
  result: unknown;
  missing: boolean;
};

export type ToolDefView = {
  name: string;
  description: string;
  parameters: Record<string, unknown> | null;
};

export type ChatLine = {
  role: string;
  body: string;
  badge: string;
  isOutput: boolean;
};

export type AssembleRow = {
  index: number;
  name: string;
  slot: string;
  priority: string;
  reserved: string;
  budget: string;
  used: string;
  truncated: string;
  sources: string;
};

export type PromptRefView = {
  name: string;
  version: string;
  catalogVersion: number | null;
};

export type GenerationText = {
  text: string;
  dropReason: string;
};

export type RenderedView =
  | { kind: "turn"; user: string; reply: string }
  | {
      kind: "generation";
      prompt: PromptRefView | null;
      history: ChatLine[];
      visible: ChatLine[];
      definitions: ToolDefView[];
      tools: ToolCallView[];
      texts: GenerationText[];
    }
  | { kind: "tool"; call: ToolCallView }
  | {
      kind: "guardrail";
      side: "input" | "output";
      gate: string;
      kdlId: string;
      text: string;
    }
  | { kind: "speech"; mode: "stt" | "tts"; model: string; chars: string; text: string }
  | { kind: "assemble"; documentChars: string; rows: AssembleRow[]; full: boolean }
  | {
      kind: "provenance";
      chunk: string;
      accepted: boolean | null;
      dropReason: string;
      pairNote: string;
    }
  | { kind: "agent"; name: string; description: string }
  | { kind: "session"; fields: { label: string; value: string }[] }
  | { kind: "fallback"; input: unknown; output: unknown };

export function catalogVersionOf(version: string): number | null {
  if (!/^[1-9]\d*$/.test(version)) {
    return null;
  }
  const n = Number(version);
  return Number.isSafeInteger(n) ? n : null;
}

export function renderedView(obs: Observation, sessionId: string): RenderedView {
  if (obs.id === sessionNodeId(sessionId) || obs.name === "kodama.session") {
    return sessionView(obs);
  }
  if (obs.name === "kodama.turn" || strAttr(obs.attributes, "kodama.operation") === "turn") {
    return { kind: "turn", user: obs.turn_user, reply: obs.turn_reply };
  }
  if (obs.name === "kodama.context.assemble" || strAttr(obs.attributes, "kodama.operation") === "assemble") {
    return assembleView(obs);
  }
  if (obs.name === "kodama.provenance" || strAttr(obs.attributes, "kodama.operation") === "provenance") {
    return provenanceView(obs);
  }
  if (obs.type === "GENERATION") {
    return generationView(obs);
  }
  if (obs.type === "TOOL") {
    return toolView(obs);
  }
  if (obs.type === "GUARDRAIL") {
    return guardrailView(obs);
  }
  if (obs.type === "STT") {
    return {
      kind: "speech",
      mode: "stt",
      model: strAttr(obs.attributes, "kodama.stt.model"),
      chars: String(obs.attributes["kodama.stt.chars"] ?? ""),
      text: obs.turn_user,
    };
  }
  if (obs.type === "TTS") {
    return {
      kind: "speech",
      mode: "tts",
      model: strAttr(obs.attributes, "kodama.tts.model"),
      chars: String(obs.attributes["kodama.tts.chars"] ?? ""),
      text: obs.turn_reply,
    };
  }
  if (obs.type === "AGENT") {
    return {
      kind: "agent",
      name: strAttr(obs.attributes, "gen_ai.agent.name"),
      description: strAttr(obs.attributes, "gen_ai.agent.description"),
    };
  }
  if (obs.name === "openai.responses") {
    return responsesView(obs);
  }
  return { kind: "fallback", input: obs.input, output: obs.output };
}

function responsesView(obs: Observation): RenderedView {
  const visible: ChatLine[] = [];
  if (isRecord(obs.input)) {
    const instructions = obs.input.instructions;
    if (typeof instructions === "string" && instructions !== "") {
      visible.push({ role: "system", body: instructions, badge: "", isOutput: false });
    }
    const items = obs.input.input;
    if (Array.isArray(items)) {
      for (const item of items) {
        const line = responsesItemLine(item, false);
        if (line !== null) {
          visible.push(line);
        }
      }
    }
  }
  for (const item of responsesOutputItems(obs.output)) {
    const line = responsesItemLine(item, true);
    if (line !== null) {
      visible.push(line);
    }
  }
  return {
    kind: "generation",
    prompt: null,
    history: [],
    visible,
    definitions: toolDefinitions(obs.input),
    tools: [],
    texts: [],
  };
}

function responsesOutputItems(output: unknown): unknown[] {
  if (output === null || output === undefined) {
    return [];
  }
  if (Array.isArray(output)) {
    return output;
  }
  if (isRecord(output) && Array.isArray(output.output)) {
    return output.output;
  }
  throw new Error("openai.responses output is not an item array");
}

function toolDefinitions(input: unknown): ToolDefView[] {
  if (!isRecord(input)) {
    return [];
  }
  const tools = input.tools;
  if (tools === undefined || tools === null) {
    return [];
  }
  if (!Array.isArray(tools)) {
    throw new Error("openai.responses input.tools is not an array");
  }
  return tools.map((tool, i) => {
    if (!isRecord(tool)) {
      throw new Error(`input.tools[${i}] is not an object`);
    }
    return {
      name: typeof tool.name === "string" ? tool.name : "",
      description: typeof tool.description === "string" ? tool.description : "",
      parameters: isRecord(tool.parameters) ? tool.parameters : null,
    };
  });
}

function responsesItemLine(item: unknown, isOutput: boolean): ChatLine | null {
  if (!isRecord(item)) {
    return null;
  }
  const type = typeof item.type === "string" ? item.type : "message";
  if (type === "reasoning") {
    const body = responsesReasoningText(item);
    if (body === "") {
      return null;
    }
    return { role: "assistant", body, badge: "reasoning", isOutput };
  }
  if (type === "function_call") {
    const name = typeof item.name === "string" ? item.name : "";
    const args =
      typeof item.arguments === "string" ? item.arguments : stringifyUnknown(item.arguments);
    return { role: "assistant", body: args, badge: name, isOutput };
  }
  if (type === "function_call_output") {
    const body = typeof item.output === "string" ? item.output : stringifyUnknown(item.output);
    const callId = typeof item.call_id === "string" ? item.call_id : "";
    return { role: "tool", body, badge: callId, isOutput };
  }
  const role = displayRole(
    typeof item.role === "string" ? item.role : isOutput ? "assistant" : "user",
  );
  return { role, body: responsesItemText(item), badge: "", isOutput };
}

function responsesItemText(item: Record<string, unknown>): string {
  const content = item.content;
  if (typeof content === "string") {
    return content;
  }
  if (!Array.isArray(content)) {
    return "";
  }
  const parts: string[] = [];
  for (const part of content) {
    if (isRecord(part) && typeof part.text === "string") {
      parts.push(part.text);
    }
  }
  return parts.join("");
}

function responsesReasoningText(item: Record<string, unknown>): string {
  const parts: string[] = [];
  const content = responsesItemText(item);
  if (content !== "") {
    parts.push(content);
  }
  const summary = item.summary;
  if (typeof summary === "string" && summary !== "") {
    parts.push(summary);
  } else if (Array.isArray(summary)) {
    for (const part of summary) {
      if (typeof part === "string" && part !== "") {
        parts.push(part);
      } else if (isRecord(part) && typeof part.text === "string" && part.text !== "") {
        parts.push(part.text);
      }
    }
  }
  return parts.join("");
}

function stringifyUnknown(value: unknown): string {
  if (value === undefined || value === null) {
    return "";
  }
  if (typeof value === "string") {
    return value;
  }
  return JSON.stringify(value);
}

function displayRole(role: string): string {
  const lower = role.toLowerCase();
  if (lower === "model") {
    return "assistant";
  }
  return lower === "" ? "message" : lower;
}

function promptRef(obs: Observation): PromptRefView | null {
  const fromPayload = promptFromPayload(obs.input);
  const name = strAttr(obs.attributes, "kodama.prompt.name") || fromPayload.name;
  const version =
    fromPayload.version || strAttr(obs.attributes, "kodama.prompt.version");
  if (name === "" && version === "") {
    return null;
  }
  return { name, version, catalogVersion: catalogVersionOf(version) };
}

function promptFromPayload(input: unknown): { name: string; version: string } {
  if (typeof input !== "object" || input === null || Array.isArray(input)) {
    return { name: "", version: "" };
  }
  const prompts = (input as Record<string, unknown>).prompts;
  if (prompts === undefined || prompts === null) {
    return { name: "", version: "" };
  }
  if (!Array.isArray(prompts)) {
    throw new Error("llm.request prompts is not an array");
  }
  const first = prompts[0];
  if (typeof first !== "object" || first === null || Array.isArray(first)) {
    return { name: "", version: "" };
  }
  const row = first as Record<string, unknown>;
  return {
    name: typeof row.name === "string" ? row.name : "",
    version: typeof row.version === "string" ? row.version : "",
  };
}

type RequestMessage = {
  role: string;
  chars: number;
  workingMemory: boolean;
};

function requestMessages(input: unknown): RequestMessage[] {
  if (input === null || input === undefined) {
    return [];
  }
  if (typeof input !== "object" || Array.isArray(input)) {
    throw new Error("generation input is not an object");
  }
  const raw = (input as Record<string, unknown>).messages;
  if (raw === undefined || raw === null) {
    return [];
  }
  if (!Array.isArray(raw)) {
    throw new Error("llm.request messages is not an array");
  }
  return raw.map((item, i) => {
    if (typeof item !== "object" || item === null || Array.isArray(item)) {
      throw new Error(`messages[${i}] is not an object`);
    }
    const row = item as Record<string, unknown>;
    return {
      role: displayRole(typeof row.role === "string" ? row.role : ""),
      chars: typeof row.chars === "number" ? row.chars : 0,
      workingMemory: row.working_memory === true,
    };
  });
}

function charsLine(msg: RequestMessage, turnUser: string, isLastUser: boolean): ChatLine {
  if (msg.workingMemory) {
    return {
      role: msg.role,
      body: `${msg.chars} characters`,
      badge: "working memory",
      isOutput: false,
    };
  }
  if (isLastUser && turnUser.length === msg.chars) {
    return { role: msg.role, body: turnUser, badge: "", isOutput: false };
  }
  return {
    role: msg.role,
    body: `${msg.chars} characters`,
    badge: "",
    isOutput: false,
  };
}

function generationView(obs: Observation): RenderedView {
  const messages = requestMessages(obs.input);
  let lastUserIndex = -1;
  for (let i = messages.length - 1; i >= 0; i--) {
    const msg = messages[i]!;
    if (msg.role === "user" && !msg.workingMemory) {
      lastUserIndex = i;
      break;
    }
  }
  const history: ChatLine[] = [];
  const visible: ChatLine[] = [];
  for (let i = 0; i < messages.length; i++) {
    const line = charsLine(messages[i]!, obs.turn_user, i === lastUserIndex);
    if (lastUserIndex >= 0 && i < lastUserIndex) {
      history.push(line);
    } else {
      visible.push(line);
    }
  }
  const texts = obs.events
    .filter((event) => event.type === "llm.text")
    .map((event) => ({
      text: event.text,
      dropReason: event.drop_reason,
    }));
  return {
    kind: "generation",
    prompt: promptRef(obs),
    history,
    visible,
    definitions: [],
    tools: collapseToolCalls(obs.events),
    texts,
  };
}

function collapseToolCalls(events: LoopEvent[]): ToolCallView[] {
  const order: string[] = [];
  const byKey = new Map<
    string,
    { name: string; callId: string; args: Record<string, unknown> | null; result: unknown }
  >();
  let anon = 0;
  for (const event of events) {
    if (event.type !== "tool.call" && event.type !== "tool.result") {
      continue;
    }
    let key = event.call_id;
    if (key === "") {
      if (event.type === "tool.call") {
        key = `anon:${anon}`;
        anon += 1;
      } else {
        key = order[order.length - 1] ?? `anon:${anon}`;
      }
    }
    let row = byKey.get(key);
    if (!row) {
      row = { name: event.name, callId: event.call_id, args: null, result: undefined };
      byKey.set(key, row);
      order.push(key);
    }
    if (event.name !== "") {
      row.name = event.name;
    }
    if (event.call_id !== "") {
      row.callId = event.call_id;
    }
    if (event.type === "tool.call") {
      row.args = event.args;
    } else {
      row.result = event.result;
    }
  }
  const numbered = order.length > 1;
  return order.map((key, i) => {
    const row = byKey.get(key);
    if (!row) {
      throw new Error(`tool call ${key} missing after collapse`);
    }
    return {
      number: numbered ? i + 1 : null,
      name: row.name,
      callId: row.callId,
      args: row.args,
      result: row.result,
      missing: false,
    };
  });
}

function toolView(obs: Observation): RenderedView {
  const collapsed = collapseToolCalls(obs.events);
  if (collapsed.length > 1) {
    throw new Error(`TOOL span ${obs.name} has ${collapsed.length} tool calls`);
  }
  if (collapsed.length === 1) {
    return { kind: "tool", call: collapsed[0]! };
  }
  const args = isRecord(obs.input) ? obs.input : null;
  const hasOutput = obs.output !== null && obs.output !== undefined;
  if (args !== null || hasOutput) {
    const name = strAttr(obs.attributes, "gen_ai.tool.name");
    return {
      kind: "tool",
      call: {
        number: null,
        name: name !== "" ? name : obs.name,
        callId: strAttr(obs.attributes, "gen_ai.tool.call.id"),
        args,
        result: obs.output,
        missing: false,
      },
    };
  }
  return {
    kind: "tool",
    call: {
      number: null,
      name: strAttr(obs.attributes, "gen_ai.tool.name"),
      callId: strAttr(obs.attributes, "gen_ai.tool.call.id"),
      args: null,
      result: undefined,
      missing: true,
    },
  };
}

function guardrailView(obs: Observation): RenderedView {
  const side: "input" | "output" =
    obs.name === "kodama.guardrail.output" || obs.name.endsWith(".output")
      ? "output"
      : "input";
  const gate =
    side === "input"
      ? strAttr(obs.attributes, "kodama.gate.input")
      : strAttr(obs.attributes, "kodama.gate.output");
  return {
    kind: "guardrail",
    side,
    gate,
    kdlId: strAttr(obs.attributes, "kodama.kdl_id"),
    text: side === "input" ? obs.turn_user : obs.turn_reply,
  };
}

function assembleView(obs: Observation): RenderedView {
  const assembled = [...obs.events].reverse().find((event) => event.type === "context.assembled");
  const payload = assembled?.payload ?? (isRecord(obs.output) ? obs.output : null);
  if (payload && Array.isArray(payload.contributions)) {
    const rows = payload.contributions.map((item, index) => {
      if (typeof item !== "object" || item === null || Array.isArray(item)) {
        throw new Error(`contributions[${index}] is not an object`);
      }
      const row = item as Record<string, unknown>;
      const sources = Array.isArray(row.sources)
        ? row.sources
            .map((src) => {
              if (typeof src !== "object" || src === null || Array.isArray(src)) {
                return String(src);
              }
              const path = (src as Record<string, unknown>).path;
              return typeof path === "string" ? path : JSON.stringify(src);
            })
            .join(", ")
        : "";
      return {
        index,
        name: String(row.name ?? ""),
        slot: String(row.slot ?? ""),
        priority: String(row.priority ?? ""),
        reserved: String(row.reserved ?? ""),
        budget: String(row.budget ?? ""),
        used: String(row.used ?? ""),
        truncated: String(row.truncated ?? ""),
        sources,
      };
    });
    return {
      kind: "assemble",
      documentChars: payload.document_chars !== undefined ? String(payload.document_chars) : "",
      rows,
      full: true,
    };
  }
  return {
    kind: "assemble",
    documentChars: "",
    rows: contributionsFromAttrs(obs.attributes),
    full: false,
  };
}

function contributionsFromAttrs(attrs: Record<string, unknown>): AssembleRow[] {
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
    .map(([index, fields]) => ({
      index,
      name: fields.name ?? "",
      slot: "",
      priority: "",
      reserved: "",
      budget: "",
      used: fields.used ?? "",
      truncated: fields.truncated ?? "",
      sources: "",
    }));
}

function provenanceView(obs: Observation): RenderedView {
  const chunkEvent = obs.events.find((event) => event.type === "llm.text");
  return {
    kind: "provenance",
    chunk: chunkEvent?.text ?? "",
    accepted: boolAttr(obs.attributes, "kodama.accepted") ?? chunkEvent?.accepted ?? null,
    dropReason: strAttr(obs.attributes, "kodama.drop_reason") || (chunkEvent?.drop_reason ?? ""),
    pairNote: obs.pair_note,
  };
}

function sessionView(obs: Observation): RenderedView {
  return {
    kind: "session",
    fields: [
      { label: "Presence", value: String(obs.attributes.presence_slug ?? "") },
      { label: "Role", value: String(obs.attributes.role ?? "") },
      { label: "Text mode", value: String(obs.attributes.text_mode ?? "") },
      { label: "Created", value: String(obs.attributes.created_at ?? "") },
      { label: "Ended", value: String(obs.attributes.ended_at ?? "") },
    ],
  };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
