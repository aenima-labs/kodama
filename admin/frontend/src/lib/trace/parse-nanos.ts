import type { SessionTracesDocument, SpanDump, SpanStatus, TraceRow } from "./types";

/** Quote integer `*unix_nano` fields so JSON.parse keeps them as strings. */
const UNIX_NANO_NUMBER = /"([^"\\]*unix_nano)"\s*:\s*(-?\d+)\b/g;

export function quoteUnixNanoFields(raw: string): string {
  return raw.replace(UNIX_NANO_NUMBER, `"$1":"$2"`);
}

export function parseJsonWithUnixNanos(raw: string): unknown {
  return JSON.parse(quoteUnixNanoFields(raw));
}

export function asNano(value: unknown, label: string): bigint {
  if (typeof value === "string") {
    if (!/^-?\d+$/.test(value)) {
      throw new Error(`${label} is not a decimal integer`);
    }
    return BigInt(value);
  }
  if (typeof value === "number") {
    if (!Number.isInteger(value)) {
      throw new Error(`${label} is not an integer`);
    }
    return BigInt(value);
  }
  throw new Error(`${label} is missing`);
}

export function nsOffset(value: bigint, label: string): number {
  if (value > BigInt(Number.MAX_SAFE_INTEGER) || value < BigInt(Number.MIN_SAFE_INTEGER)) {
    throw new Error(`${label} exceeds Number.MAX_SAFE_INTEGER`);
  }
  return Number(value);
}

function asRecord(value: unknown, label: string): Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error(`${label} is not an object`);
  }
  return value as Record<string, unknown>;
}

function asArray(value: unknown, label: string): unknown[] {
  if (!Array.isArray(value)) {
    throw new Error(`${label} is not an array`);
  }
  return value;
}

function asString(value: unknown, label: string): string {
  if (typeof value !== "string") {
    throw new Error(`${label} is not a string`);
  }
  return value;
}

function parseSpan(value: unknown, label: string): SpanDump {
  const row = asRecord(value, label);
  const attrsRaw = row.attributes;
  let attributes: Record<string, unknown> = {};
  if (attrsRaw !== undefined && attrsRaw !== null) {
    attributes = asRecord(attrsRaw, `${label}.attributes`);
  }
  return {
    name: asString(row.name, `${label}.name`),
    span_id: asString(row.span_id, `${label}.span_id`),
    parent_span_id: typeof row.parent_span_id === "string" ? row.parent_span_id : "",
    start_unix_nano: row.start_unix_nano,
    end_unix_nano: row.end_unix_nano,
    attributes,
    input: optionalRecord(row.input, `${label}.input`),
    output: optionalOutput(row.output, `${label}.output`),
    status: parseStatus(row.status),
    error: row.error === undefined ? null : row.error,
  };
}

function parseStatus(value: unknown): SpanStatus | null {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return null;
  }
  const row = value as Record<string, unknown>;
  if (typeof row.code !== "string" || row.code === "") {
    return null;
  }
  return {
    code: row.code,
    message: typeof row.message === "string" ? row.message : "",
  };
}

function optionalRecord(value: unknown, label: string): Record<string, unknown> | null {
  if (value === undefined || value === null) {
    return null;
  }
  return asRecord(value, label);
}

function optionalOutput(value: unknown, label: string): unknown {
  if (value === undefined || value === null) {
    return null;
  }
  if (Array.isArray(value)) {
    return value;
  }
  if (typeof value === "object") {
    return value;
  }
  throw new Error(`${label} is not an array or object`);
}

function parseTraceRow(value: unknown, label: string): TraceRow {
  const row = asRecord(value, label);
  return {
    turn_id: asString(row.turn_id, `${label}.turn_id`),
    trace_id: asString(row.trace_id, `${label}.trace_id`),
    spans: asArray(row.spans, `${label}.spans`).map((span, i) =>
      parseSpan(span, `${label}.spans[${i}]`),
    ),
  };
}

export function parseSessionTraces(raw: string): SessionTracesDocument {
  const parsed = parseJsonWithUnixNanos(raw);
  const row = asRecord(parsed, "session traces");
  return {
    session_id: asString(row.session_id, "session_id"),
    traces: asArray(row.traces, "traces").map((trace, i) => parseTraceRow(trace, `traces[${i}]`)),
  };
}
