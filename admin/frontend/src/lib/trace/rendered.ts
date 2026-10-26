import { spanErrorStack } from "../eval-run-error";
import type { Observation } from "./types";

export type ToolCallView = {
  number: number | null;
  name: string;
  callId: string;
  args: unknown;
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
  call?: ToolCallView;
};

export type ErrorView = {
  message: string;
  type: string;
  param: string;
  code: string;
  statusMessage: string;
  stack: string;
};

export type RenderedView =
  | { kind: "none" }
  | { kind: "turn"; user: string; reply: string }
  | {
      kind: "content";
      prompts: unknown[];
      messages: unknown[];
      tools: unknown[];
      output: unknown;
      error?: ErrorView;
    }
  | {
      kind: "generation";
      visible: ChatLine[];
      definitions: ToolDefView[];
      error?: ErrorView;
    }
  | { kind: "fallback"; input: unknown; output: unknown; error?: ErrorView };

export function renderedView(obs: Observation, _sessionId: string): RenderedView {
  if (obs.name === "kodama.session" || obs.name.startsWith("invoke_agent")) {
    return { kind: "none" };
  }
  if (obs.name === "kodama.turn") {
    return { kind: "turn", user: obs.turn_user, reply: obs.turn_reply };
  }
  if (obs.name.startsWith("generate_content")) {
    return contentView(obs);
  }
  if (obs.name === "openai.responses") {
    return responsesView(obs);
  }
  return { kind: "fallback", input: obs.input, output: obs.output, error: errorView(obs) };
}

function contentView(obs: Observation): RenderedView {
  if (!isRecord(obs.input)) {
    throw new Error("generate_content input is not an object");
  }
  return {
    kind: "content",
    prompts: contentList(obs.input.prompts, "prompts"),
    messages: contentList(obs.input.messages, "messages"),
    tools: contentList(obs.input.tools, "tools"),
    output: obs.output,
    error: errorView(obs),
  };
}

function contentList(raw: unknown, name: string): unknown[] {
  if (raw === undefined || raw === null) {
    return [];
  }
  if (!Array.isArray(raw)) {
    throw new Error(`generate_content input.${name} is not an array`);
  }
  return raw;
}

function responsesView(obs: Observation): RenderedView {
  const visible: ChatLine[] = [];
  const pending = new Map<string, ToolCallView>();
  if (isRecord(obs.input)) {
    const instructions = obs.input.instructions;
    if (typeof instructions === "string" && instructions !== "") {
      visible.push({ role: "system", body: instructions, badge: "", isOutput: false });
    }
    const items = obs.input.input;
    if (Array.isArray(items)) {
      appendResponseItems(items, false, pending, visible);
    }
  }
  appendResponseItems(responsesOutputItems(obs.output), true, pending, visible);
  return {
    kind: "generation",
    visible,
    definitions: toolDefinitions(obs.input),
    error: errorView(obs),
  };
}

function appendResponseItems(
  items: unknown[],
  isOutput: boolean,
  pending: Map<string, ToolCallView>,
  visible: ChatLine[],
): void {
  const lastUser = isOutput ? -1 : lastUserMessageIndex(items);
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (!isRecord(item)) {
      continue;
    }
    const type = typeof item.type === "string" ? item.type : "message";
    if (type === "function_call") {
      const call = responseFunctionCall(item);
      if (call.callId !== "") {
        pending.set(call.callId, call);
      }
      visible.push({ role: "tool", body: "", badge: call.name, isOutput, call });
      continue;
    }
    if (type === "function_call_output") {
      attachFunctionOutput(item, isOutput, pending, visible);
      continue;
    }
    const line = responsesItemLine(item, isOutput);
    if (line === null) {
      continue;
    }
    if (line.badge === "" && !isOutput) {
      line.badge = requestItemBadge(item, line, i, lastUser);
    }
    visible.push(line);
  }
}

function responseFunctionCall(item: Record<string, unknown>): ToolCallView {
  return {
    number: null,
    name: typeof item.name === "string" ? item.name : "",
    callId: typeof item.call_id === "string" ? item.call_id : "",
    args: structuralValue(item.arguments ?? null),
    result: undefined,
    missing: false,
  };
}

function attachFunctionOutput(
  item: Record<string, unknown>,
  isOutput: boolean,
  pending: Map<string, ToolCallView>,
  visible: ChatLine[],
): void {
  const callId = typeof item.call_id === "string" ? item.call_id : "";
  const output = structuralValue(item.output ?? null);
  const existing = callId !== "" ? pending.get(callId) : undefined;
  if (existing) {
    existing.result = output;
    return;
  }
  visible.push({
    role: "tool",
    body: "",
    badge: callId,
    isOutput,
    call: {
      number: null,
      name: "",
      callId,
      args: null,
      result: output,
      missing: false,
    },
  });
}

function structuralValue(value: unknown): unknown {
  if (value === undefined || value === null) {
    return null;
  }
  if (typeof value !== "string") {
    return value;
  }
  const trimmed = value.trim();
  if (trimmed.length < 2) {
    return value;
  }
  const open = trimmed[0];
  const close = trimmed[trimmed.length - 1];
  if (!((open === "{" && close === "}") || (open === "[" && close === "]"))) {
    return value;
  }
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed !== null && typeof parsed === "object") {
      return parsed;
    }
  } catch {
    return value;
  }
  return value;
}

function errorView(obs: Observation): ErrorView {
  const record = isRecord(obs.error) ? obs.error : null;
  const message = textField(record?.message) || (typeof obs.error === "string" ? obs.error : "");
  const statusMessage = obs.status?.code === "error" ? (obs.status.message ?? "") : "";
  return {
    message,
    type: textField(record?.type),
    param: textField(record?.param),
    code: textField(record?.code),
    statusMessage: statusMessage === message ? "" : statusMessage,
    stack: spanErrorStack(obs.error),
  };
}

function textField(value: unknown): string {
  return typeof value === "string" ? value : "";
}

const workingMemorySentinel = "# kodama-working-memory";

function lastUserMessageIndex(items: unknown[]): number {
  let last = -1;
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (!isRecord(item)) {
      continue;
    }
    const type = typeof item.type === "string" ? item.type : "message";
    if (type === "function_call" || type === "function_call_output" || type === "reasoning") {
      continue;
    }
    const role = typeof item.role === "string" ? item.role.toLowerCase() : "user";
    if (role === "user") {
      last = i;
    }
  }
  return last;
}

function requestItemBadge(item: unknown, line: ChatLine, index: number, lastUser: number): string {
  const text = isRecord(item) ? responsesItemText(item) : line.body;
  if (text.trimStart().startsWith(workingMemorySentinel)) {
    return "working memory";
  }
  if (index === lastUser) {
    return "this turn";
  }
  if (line.role === "user" || line.role === "assistant") {
    return "history";
  }
  return "";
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

function displayRole(role: string): string {
  const lower = role.toLowerCase();
  if (lower === "model") {
    return "assistant";
  }
  return lower === "" ? "message" : lower;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
