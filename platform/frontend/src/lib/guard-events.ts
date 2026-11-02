export type GuardEscalation = "warning" | "flagged" | "";

export type GuardEvent = {
  turnId: string;
  index: number;
  user: string;
  kdlId: string;
  topic: string;
  severity: string;
  output: string;
  escalation: GuardEscalation;
};

// readGuardEvents lists the turns whose guardrail gate named a KDL rule, in turn order.
export function readGuardEvents(raw: unknown): GuardEvent[] {
  if (!Array.isArray(raw)) {
    throw new Error("session.turns is not an array");
  }
  const events: GuardEvent[] = [];
  for (const [i, value] of raw.entries()) {
    const event = readGuardEvent(value, i);
    if (event) {
      events.push(event);
    }
  }
  return events;
}

// flaggedTopics names each rule and topic the session was flagged on, once.
export function flaggedTopics(events: GuardEvent[]): string[] {
  const seen = new Set<string>();
  for (const event of events) {
    if (event.escalation === "flagged") {
      seen.add(guardLabel(event));
    }
  }
  return [...seen];
}

export function guardLabel(event: GuardEvent): string {
  return event.topic === "" ? event.kdlId : `${event.kdlId} ${event.topic}`;
}

function readGuardEvent(value: unknown, i: number): GuardEvent | null {
  const row = asRecord(value, `turns[${i}]`);
  if (row.gate == null) {
    return null;
  }
  const gate = asRecord(row.gate, `turns[${i}].gate`);
  const kdlId = readString(gate.kdl_id, `turns[${i}].gate.kdl_id`);
  if (kdlId === "") {
    return null;
  }
  const turnId = readString(row.turn_id, `turns[${i}].turn_id`);
  const index = row.index;
  if (typeof index !== "number" || !Number.isInteger(index)) {
    throw new Error(`turns[${i}].index is not an integer`);
  }
  return {
    turnId,
    index,
    user: readString(row.user, `turns[${i}].user`),
    kdlId,
    topic: readString(gate.topic, `turns[${i}].gate.topic`),
    severity: readString(gate.severity, `turns[${i}].gate.severity`),
    output: readString(gate.output, `turns[${i}].gate.output`),
    escalation: readEscalation(gate.escalation, i),
  };
}

function readEscalation(value: unknown, i: number): GuardEscalation {
  const text = readString(value, `turns[${i}].gate.escalation`);
  if (text !== "" && text !== "warning" && text !== "flagged") {
    throw new Error(`turns[${i}].gate.escalation is ${JSON.stringify(text)}`);
  }
  return text;
}

function readString(value: unknown, label: string): string {
  if (value == null) {
    return "";
  }
  if (typeof value !== "string") {
    throw new Error(`${label} is not a string`);
  }
  return value;
}

function asRecord(value: unknown, label: string): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new Error(`${label} is not an object`);
  }
  return value as Record<string, unknown>;
}
