export type ObservationType =
  | "GENERATION"
  | "AGENT"
  | "TOOL"
  | "GUARDRAIL"
  | "CLASSIFIER"
  | "STT"
  | "TTS"
  | "SPAN";

export type Observation = {
  id: string;
  trace_id: string;
  parent_observation_id: string | null;
  parent_span_id: string;
  type: ObservationType;
  name: string;
  start_offset_ns: number;
  duration_ns: number;
  attributes: Record<string, unknown>;
  input: unknown;
  output: unknown;
  model: string;
  provider: string;
  input_tokens: number | null;
  output_tokens: number | null;
  ttft_ns: number | null;
  turn_id: string;
  events: LoopEvent[];
  turn_user: string;
  turn_reply: string;
  pair_note: string;
  status: SpanStatus | null;
  error: unknown;
};

export type SpanNode = Observation & {
  children: SpanNode[];
  startOffsetNs: number;
};

export type SpanStatus = {
  code: string;
  message?: string;
};

export type SpanDump = {
  name: string;
  span_id: string;
  parent_span_id: string;
  start_unix_nano: unknown;
  end_unix_nano: unknown;
  attributes: Record<string, unknown>;
  input?: Record<string, unknown> | null;
  output?: unknown;
  status?: SpanStatus | null;
  error?: unknown;
};

export type TraceRow = {
  turn_id: string;
  trace_id: string;
  spans: SpanDump[];
};

export type SessionTracesDocument = {
  session_id: string;
  traces: TraceRow[];
};

export type LoopEvent = {
  type: string;
  t_ms: number;
  span_id: string;
  name: string;
  call_id: string;
  args: Record<string, unknown> | null;
  result: unknown;
  text: string;
  accepted: boolean | null;
  drop_reason: string;
  payload: Record<string, unknown> | null;
};

export type SessionTurn = {
  turn_id: string;
  index: number;
  user: string;
  reply: string;
  events: LoopEvent[];
};

export type SessionDocument = {
  session_id: string;
  presence_id: string;
  presence_slug: string;
  kind: string;
  role: string;
  text_mode: boolean;
  created_at: string;
  ended_at: string | null;
  status: string;
  turns: unknown[];
};

export type Forest = {
  roots: SpanNode[];
  byId: Map<string, SpanNode>;
  durationNs: number;
  traceId: string;
};
