export type JudgeGrade = {
  grader: string;
  passed: boolean;
  soft: boolean;
  turn: number | null;
  turnId: string;
  reasoning: string;
  value: boolean | number | null;
  scale: string;
};

export type ReadoutTurnInput = {
  turnId: string;
  index: number;
  user: string;
  reply: string;
};

export type JudgeCopy = {
  id: string;
  description: string;
  prompt: string;
};

export type PlacedJudge = {
  id: string;
  label: string;
  description: string;
  prompt: string;
  passed: boolean;
  soft: boolean;
  reasoning: string;
  value: boolean | number | null;
  scale: string;
  expanded: boolean;
  unmatchedLabel: string;
};

export type PlacedTurn = {
  turnId: string;
  index: number;
  user: string;
  reply: string;
  failed: boolean;
  judges: PlacedJudge[];
};

export type CaseReadoutModel = {
  heading: string;
  description: string;
  turns: PlacedTurn[];
  trailing: PlacedJudge[];
};

export function caseHeading(caseId: string, title: string): string {
  const trimmed = title.trim();
  if (trimmed !== "") {
    return trimmed;
  }
  const slash = caseId.indexOf("/");
  return slash === -1 ? caseId : caseId.slice(slash + 1);
}

export function readSessionTurns(raw: unknown): ReadoutTurnInput[] {
  if (!Array.isArray(raw)) {
    throw new Error("session.turns is not an array");
  }
  const turns = raw.map((turn, i) => readTurn(turn, i));
  assertReadoutTurns(turns);
  return turns;
}

export function readJudgeGrades(raw: unknown): JudgeGrade[] {
  if (raw == null) {
    return [];
  }
  if (!Array.isArray(raw)) {
    throw new Error("grades is not an array");
  }
  const grades: JudgeGrade[] = [];
  for (let i = 0; i < raw.length; i++) {
    const grade = readGrade(raw[i], i);
    if (grade) {
      grades.push(grade);
    }
  }
  return grades;
}

export function placeCaseReadout(input: {
  caseId: string;
  title: string;
  description: string;
  turns: ReadoutTurnInput[];
  grades: JudgeGrade[];
  graders: JudgeCopy[];
}): CaseReadoutModel {
  assertReadoutTurns(input.turns);
  const copies = judgeCopyMap(input.graders);
  const attached = new Map<string, PlacedJudge[]>();
  const trailing: PlacedJudge[] = [];
  for (const [index, grade] of input.grades.entries()) {
    const turn = attachedTurn(input.turns, grade);
    const placed = placeJudge(grade, copies.get(grade.grader), index, turn ? "" : unmatchedLabel(grade));
    if (turn) {
      const list = attached.get(turn.turnId) ?? [];
      list.push(placed);
      attached.set(turn.turnId, list);
      continue;
    }
    trailing.push(placed);
  }
  return {
    heading: caseHeading(input.caseId, input.title),
    description: input.description,
    turns: input.turns.map((turn) => {
      const judges = attached.get(turn.turnId) ?? [];
      return {
        turnId: turn.turnId,
        index: turn.index,
        user: turn.user,
        reply: turn.reply,
        failed: judges.some((judge) => !judge.passed),
        judges,
      };
    }),
    trailing,
  };
}

function assertReadoutTurns(turns: ReadoutTurnInput[]): void {
  const ids = new Set<string>();
  const indexes = new Set<number>();
  for (const turn of turns) {
    if (turn.turnId === "") {
      throw new Error("session turn is missing turn_id");
    }
    if (ids.has(turn.turnId)) {
      throw new Error(`duplicate turn_id ${turn.turnId}`);
    }
    if (indexes.has(turn.index)) {
      throw new Error(`duplicate turn index ${turn.index}`);
    }
    ids.add(turn.turnId);
    indexes.add(turn.index);
  }
}

function readTurn(value: unknown, index: number): ReadoutTurnInput {
  const row = asRecord(value, `turns[${index}]`);
  const turnId = row.turn_id;
  if (typeof turnId !== "string" || turnId === "") {
    throw new Error(`turns[${index}].turn_id is not a string`);
  }
  const turnIndex = row.index;
  if (typeof turnIndex !== "number" || !Number.isInteger(turnIndex)) {
    throw new Error(`turns[${index}].index is not an integer`);
  }
  const user = row.user;
  if (typeof user !== "string") {
    throw new Error(`turns[${index}].user is not a string`);
  }
  const reply = row.reply;
  if (typeof reply !== "string") {
    throw new Error(`turns[${index}].reply is not a string`);
  }
  return { turnId, index: turnIndex, user, reply };
}

function readGrade(value: unknown, index: number): JudgeGrade | null {
  const row = asRecord(value, `grades[${index}]`);
  if (!("kind" in row) || row.kind == null) {
    return null;
  }
  if (typeof row.kind !== "string") {
    throw new Error(`grades[${index}].kind is not a string`);
  }
  if (row.kind !== "judge") {
    return null;
  }
  const grader = row.grader;
  if (typeof grader !== "string" || grader === "") {
    throw new Error(`grades[${index}].grader is not a string`);
  }
  if (typeof row.passed !== "boolean") {
    throw new Error(`grades[${index}].passed is not a boolean`);
  }
  return {
    grader,
    passed: row.passed,
    soft: readSoft(row.soft, index),
    turn: readTurnNumber(row.turn, index),
    turnId: readTurnId(row.turn_id, index),
    reasoning: readString(row.reasoning, `grades[${index}].reasoning`, ""),
    value: readValue(row.value, index),
    scale: readString(row.scale, `grades[${index}].scale`, "boolean"),
  };
}

function readSoft(value: unknown, index: number): boolean {
  if (value == null) {
    return false;
  }
  if (typeof value !== "boolean") {
    throw new Error(`grades[${index}].soft is not a boolean`);
  }
  return value;
}

function readTurnNumber(value: unknown, index: number): number | null {
  if (value == null) {
    return null;
  }
  if (typeof value !== "number" || !Number.isInteger(value)) {
    throw new Error(`grades[${index}].turn is not an integer`);
  }
  return value;
}

function readTurnId(value: unknown, index: number): string {
  if (value == null) {
    return "";
  }
  if (typeof value !== "string") {
    throw new Error(`grades[${index}].turn_id is not a string`);
  }
  return value;
}

function readString(value: unknown, label: string, fallback: string): string {
  if (value == null) {
    return fallback;
  }
  if (typeof value !== "string") {
    throw new Error(`${label} is not a string`);
  }
  return value;
}

function readValue(value: unknown, index: number): boolean | number | null {
  if (value == null) {
    return null;
  }
  if (typeof value === "boolean") {
    return value;
  }
  if (typeof value === "number" && Number.isFinite(value)) {
    return value;
  }
  throw new Error(`grades[${index}].value is not a boolean or number`);
}

function judgeCopyMap(graders: JudgeCopy[]): Map<string, JudgeCopy> {
  const copies = new Map<string, JudgeCopy>();
  for (const grader of graders) {
    if (copies.has(grader.id)) {
      throw new Error(`duplicate grader ${grader.id}`);
    }
    copies.set(grader.id, grader);
  }
  return copies;
}

function attachedTurn(turns: ReadoutTurnInput[], grade: JudgeGrade): ReadoutTurnInput | null {
  if (grade.turnId !== "") {
    const byId = turns.find((turn) => turn.turnId === grade.turnId);
    if (byId) {
      return byId;
    }
  }
  if (grade.turn !== null) {
    const byIndex = turns.find((turn) => turn.index === grade.turn);
    if (byIndex) {
      return byIndex;
    }
  }
  return null;
}

function unmatchedLabel(grade: JudgeGrade): string {
  if (grade.turn !== null) {
    return `turn ${grade.turn}`;
  }
  if (grade.turnId !== "") {
    return `turn ${grade.turnId}`;
  }
  return "";
}

function placeJudge(
  grade: JudgeGrade,
  copy: JudgeCopy | undefined,
  index: number,
  unmatched: string,
): PlacedJudge {
  const description = (copy?.description ?? "").trim();
  return {
    id: `${grade.grader}:${grade.turn ?? ""}:${grade.turnId}:${index}`,
    label: description !== "" ? description : grade.grader,
    description,
    prompt: copy?.prompt ?? "",
    passed: grade.passed,
    soft: grade.soft,
    reasoning: grade.reasoning,
    value: grade.value,
    scale: grade.scale,
    expanded: !grade.passed,
    unmatchedLabel: unmatched,
  };
}

function asRecord(value: unknown, label: string): Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error(`${label} is not an object`);
  }
  const record: Record<string, unknown> = {};
  for (const [key, item] of Object.entries(value)) {
    record[key] = item;
  }
  return record;
}
