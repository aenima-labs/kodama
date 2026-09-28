import { classify, intAttr, strAttr } from "./classify";
import { asNano, nsOffset } from "./parse-nanos";
import type {
  Forest,
  LoopEvent,
  Observation,
  SessionDocument,
  SessionTracesDocument,
  SessionTurn,
  SpanDump,
  SpanNode,
} from "./types";

const OUTPUT_EVENTS = new Set(["llm.text", "tool.result", "context.assembled"]);

export function sessionNodeId(sessionId: string): string {
  return `session:${sessionId}`;
}

function emptyObservation(partial: Observation): SpanNode {
  return {
    ...partial,
    children: [],
    startOffsetNs: partial.start_offset_ns,
  };
}

function mergeEvent(obs: Observation, event: LoopEvent): void {
  obs.events.push(event);
  if (event.type === "llm.request") {
    const payload = event.payload ?? {};
    obs.input = Object.keys(payload).length > 0 ? payload : {};
    return;
  }
  if (event.type === "tool.call") {
    if (obs.input === null) {
      const payload = event.payload ?? {};
      obs.input = Object.keys(payload).length > 0 ? payload : (event.args ?? {});
    }
    return;
  }
  if (!OUTPUT_EVENTS.has(event.type)) {
    return;
  }
  const body: Record<string, unknown> =
    event.payload && typeof event.payload === "object" && !Array.isArray(event.payload)
      ? { ...event.payload }
      : {};
  if (event.text) {
    body.text = event.text;
  }
  if (event.result !== null && event.result !== undefined) {
    body.result = event.result;
  }
  obs.output = Object.keys(body).length > 0 ? body : null;
}

function isTurnSpan(span: SpanDump): boolean {
  return span.name === "kodama.turn" || strAttr(span.attributes, "kodama.operation") === "turn";
}

function isProvenance(obs: Observation): boolean {
  return obs.name === "kodama.provenance" || strAttr(obs.attributes, "kodama.operation") === "provenance";
}

function unspecifiedCallId(callId: string): boolean {
  return callId === "" || callId === "<not specified>";
}

function openaiRequestInput(attrs: Record<string, unknown>): Record<string, unknown> | null {
  const raw = attrs["kodama.openai.request"];
  if (raw === undefined || raw === null || raw === "") {
    return null;
  }
  if (typeof raw !== "string") {
    throw new Error("kodama.openai.request is not a string");
  }
  const parsed: unknown = JSON.parse(raw);
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    throw new Error("kodama.openai.request is not a JSON object");
  }
  return parsed as Record<string, unknown>;
}

function attachToolEvents(observations: Observation[], turns: SessionTurn[]): void {
  const turnById = new Map(turns.map((t) => [t.turn_id, t]));
  for (const obs of observations) {
    if (obs.type !== "TOOL") {
      continue;
    }
    const turn = turnById.get(obs.turn_id);
    if (!turn) {
      continue;
    }
    const toolName = strAttr(obs.attributes, "gen_ai.tool.name");
    const callId = strAttr(obs.attributes, "gen_ai.tool.call.id");
    if (toolName === "" || unspecifiedCallId(callId)) {
      continue;
    }
    for (const event of turn.events) {
      if (event.type !== "tool.call" && event.type !== "tool.result") {
        continue;
      }
      if (event.name !== toolName || event.call_id !== callId) {
        continue;
      }
      obs.events.push(event);
    }
  }
}

function pairProvenance(observations: Observation[]): void {
  const byParent = new Map<string, Observation[]>();
  for (const obs of observations) {
    if (!isProvenance(obs) || obs.parent_observation_id === null) {
      continue;
    }
    const list = byParent.get(obs.parent_observation_id);
    if (list) {
      list.push(obs);
    } else {
      byParent.set(obs.parent_observation_id, [obs]);
    }
  }
  const byId = new Map(observations.map((obs) => [obs.id, obs]));
  for (const [parentId, children] of byParent) {
    children.sort((a, b) => a.start_offset_ns - b.start_offset_ns);
    const parent = byId.get(parentId);
    const texts = parent ? parent.events.filter((event) => event.type === "llm.text") : [];
    if (texts.length !== children.length) {
      const note = `${texts.length} chunks, ${children.length} spans`;
      for (const child of children) {
        child.pair_note = note;
      }
      continue;
    }
    for (let i = 0; i < children.length; i++) {
      children[i]!.events.push(texts[i]!);
    }
  }
}

function spanObservation(
  span: SpanDump,
  traceId: string,
  origin: bigint,
  known: Set<string>,
): Observation {
  const start = asNano(span.start_unix_nano, `${span.name}.start_unix_nano`);
  const end = asNano(span.end_unix_nano, `${span.name}.end_unix_nano`);
  const duration = end > start ? end - start : BigInt(0);
  const parent = span.parent_span_id !== "" && known.has(span.parent_span_id)
    ? span.parent_span_id
    : null;
  const attrs = span.attributes;
  const firstTokenRaw = attrs["kodama.llm.first_token_unix_nano"];
  let ttft_ns: number | null = null;
  if (firstTokenRaw !== undefined && firstTokenRaw !== null && firstTokenRaw !== "") {
    const first = asNano(firstTokenRaw, "kodama.llm.first_token_unix_nano");
    ttft_ns = nsOffset(first > start ? first - start : BigInt(0), "ttft_ns");
  }
  const input = openaiRequestInput(attrs);
  return {
    id: span.span_id,
    trace_id: traceId,
    parent_observation_id: parent,
    type: classify(span.name, attrs),
    name: span.name,
    start_offset_ns: nsOffset(start - origin, `${span.name}.start_offset_ns`),
    duration_ns: nsOffset(duration, `${span.name}.duration_ns`),
    attributes: attrs,
    input,
    output: null,
    model: strAttr(attrs, "gen_ai.request.model") || strAttr(attrs, "gen_ai.response.model"),
    provider: strAttr(attrs, "gen_ai.provider.name"),
    input_tokens: intAttr(attrs, "gen_ai.usage.input_tokens"),
    output_tokens: intAttr(attrs, "gen_ai.usage.output_tokens"),
    ttft_ns,
    turn_id: strAttr(attrs, "turn_id"),
    events: [],
    turn_user: "",
    turn_reply: "",
    pair_note: "",
  };
}

function linkForest(observations: Observation[]): SpanNode[] {
  const nodes = new Map<string, SpanNode>();
  for (const obs of observations) {
    nodes.set(obs.id, emptyObservation(obs));
  }
  const roots: SpanNode[] = [];
  for (const node of nodes.values()) {
    const parentId = node.parent_observation_id;
    const parent = parentId ? nodes.get(parentId) : undefined;
    if (parent === undefined) {
      roots.push(node);
      continue;
    }
    parent.children.push(node);
  }
  if (observations.length > 0 && roots.length === 0) {
    throw new Error(
      `${observations.length} observations with no root; parent ids form a cycle`,
    );
  }
  return roots;
}

function latestEndNs(nodes: SpanNode[]): number {
  let latest = 0;
  const stack = [...nodes];
  while (stack.length > 0) {
    const node = stack.pop()!;
    const end = node.start_offset_ns + node.duration_ns;
    if (end > latest) {
      latest = end;
    }
    for (const child of node.children) {
      stack.push(child);
    }
  }
  return latest;
}

function asTurnEvents(raw: unknown): LoopEvent[] {
  if (raw === undefined || raw === null) {
    return [];
  }
  if (!Array.isArray(raw)) {
    throw new Error("turn.events is not an array");
  }
  return raw.map((item, i) => {
    if (typeof item !== "object" || item === null || Array.isArray(item)) {
      throw new Error(`events[${i}] is not an object`);
    }
    const row = item as Record<string, unknown>;
    if (typeof row.type !== "string") {
      throw new Error(`events[${i}].type is not a string`);
    }
    return {
      type: row.type,
      t_ms: typeof row.t_ms === "number" ? row.t_ms : 0,
      span_id: typeof row.span_id === "string" ? row.span_id : "",
      name: typeof row.name === "string" ? row.name : "",
      call_id: typeof row.call_id === "string" ? row.call_id : "",
      args:
        typeof row.args === "object" && row.args !== null && !Array.isArray(row.args)
          ? (row.args as Record<string, unknown>)
          : null,
      result: row.result ?? null,
      text: typeof row.text === "string" ? row.text : "",
      accepted: typeof row.accepted === "boolean" ? row.accepted : null,
      drop_reason: typeof row.drop_reason === "string" ? row.drop_reason : "",
      payload:
        typeof row.payload === "object" && row.payload !== null && !Array.isArray(row.payload)
          ? (row.payload as Record<string, unknown>)
          : null,
    };
  });
}

function turnsOf(session: SessionDocument): SessionTurn[] {
  const raw = session.turns;
  if (raw === undefined || raw === null) {
    return [];
  }
  if (!Array.isArray(raw)) {
    throw new Error("session.turns is not an array");
  }
  return raw.map((turn, i) => {
    if (typeof turn !== "object" || turn === null) {
      throw new Error(`turns[${i}] is not an object`);
    }
    const row = turn as SessionTurn;
    if (typeof row.turn_id !== "string") {
      throw new Error(`turns[${i}].turn_id is not a string`);
    }
    return {
      turn_id: row.turn_id,
      index: typeof row.index === "number" ? row.index : i,
      user: typeof row.user === "string" ? row.user : "",
      reply: typeof row.reply === "string" ? row.reply : "",
      events: asTurnEvents(row.events),
    };
  });
}

export function toObservations(session: SessionDocument, traces: SessionTracesDocument): Forest {
  const allSpans: { span: SpanDump; traceId: string; turnId: string }[] = [];
  for (const row of traces.traces) {
    for (const span of row.spans) {
      allSpans.push({ span, traceId: row.trace_id, turnId: row.turn_id });
    }
  }

  const traceId = traces.traces[0]?.trace_id ?? "";
  const sessionId = session.session_id;
  const rootId = sessionNodeId(sessionId);

  if (allSpans.length === 0) {
    return { roots: [], byId: new Map(), durationNs: 0, traceId };
  }

  let origin = asNano(allSpans[0]!.span.start_unix_nano, "origin.start_unix_nano");
  for (const item of allSpans) {
    const start = asNano(item.span.start_unix_nano, `${item.span.name}.start_unix_nano`);
    if (start < origin) {
      origin = start;
    }
  }

  const known = new Set(allSpans.map((item) => item.span.span_id));
  const observations: Observation[] = allSpans.map((item) => {
    const obs = spanObservation(item.span, item.traceId || traceId, origin, known);
    if (!obs.turn_id) {
      obs.turn_id = item.turnId;
    }
    return obs;
  });

  const byObs = new Map(observations.map((obs) => [obs.id, obs]));
  const turns = turnsOf(session);
  const turnById = new Map(turns.map((t) => [t.turn_id, t]));

  for (const item of allSpans) {
    const turn = turnById.get(item.turnId);
    if (!turn) {
      continue;
    }
    const obs = byObs.get(item.span.span_id);
    if (!obs) {
      continue;
    }
    obs.turn_user = turn.user;
    obs.turn_reply = turn.reply;
    if (isTurnSpan(item.span)) {
      obs.input = { user: turn.user };
      obs.output = { reply: turn.reply };
    }
  }

  for (const turn of turns) {
    for (const event of turn.events) {
      if (event.span_id === "") {
        continue;
      }
      const target = byObs.get(event.span_id);
      if (!target) {
        continue;
      }
      mergeEvent(target, event);
    }
  }

  attachToolEvents(observations, turns);
  pairProvenance(observations);

  let maxEnd = 0;
  for (const obs of observations) {
    const end = obs.start_offset_ns + obs.duration_ns;
    if (end > maxEnd) {
      maxEnd = end;
    }
  }

  const sessionObs: Observation = {
    id: rootId,
    trace_id: traceId,
    parent_observation_id: null,
    type: "SPAN",
    name: "kodama.session",
    start_offset_ns: 0,
    duration_ns: maxEnd,
    attributes: {
      presence_id: session.presence_id,
      presence_slug: session.presence_slug,
      kind: session.kind,
      role: session.role,
      text_mode: session.text_mode,
      created_at: session.created_at,
      ended_at: session.ended_at,
      status: session.status,
    },
    input: {
      presence_slug: session.presence_slug,
      role: session.role,
      text_mode: session.text_mode,
      created_at: session.created_at,
      ended_at: session.ended_at,
    },
    output: null,
    model: "",
    provider: "",
    input_tokens: null,
    output_tokens: null,
    ttft_ns: null,
    turn_id: "",
    events: [],
    turn_user: "",
    turn_reply: "",
    pair_note: "",
  };

  for (const obs of observations) {
    if (obs.parent_observation_id === null) {
      obs.parent_observation_id = rootId;
    }
  }

  const roots = linkForest([sessionObs, ...observations]);
  const byId = new Map<string, SpanNode>();
  const stack = [...roots];
  while (stack.length > 0) {
    const node = stack.pop()!;
    byId.set(node.id, node);
    for (const child of node.children) {
      stack.push(child);
    }
  }

  return {
    roots,
    byId,
    durationNs: latestEndNs(roots),
    traceId,
  };
}
