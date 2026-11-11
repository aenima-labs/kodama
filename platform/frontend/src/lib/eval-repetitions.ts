export type Repetition = {
  trials: number;
  passedTrials: number;
  k: number;
  passAtK: number;
  passHatK: number;
};

type TrialRow = {
  case_id?: unknown;
  attempt?: unknown;
  grades?: unknown;
  passed?: unknown;
};

export function repetitionsByCase(artifact: unknown): Record<string, Repetition> | null {
  if (typeof artifact !== "object" || artifact === null) {
    return null;
  }
  const results = (artifact as { results?: unknown }).results;
  if (!Array.isArray(results) || results.length === 0) {
    return null;
  }
  const grouped = new Map<string, TrialRow[]>();
  for (const item of results) {
    if (typeof item !== "object" || item === null) {
      return null;
    }
    const row = item as TrialRow;
    if (typeof row.case_id !== "string" || typeof row.attempt !== "number") {
      return null;
    }
    const current = grouped.get(row.case_id) ?? [];
    current.push(row);
    grouped.set(row.case_id, current);
  }
  const report: Record<string, Repetition> = {};
  for (const [caseId, rows] of grouped) {
    const passed = rows.filter((row) => trialPassed(row)).length;
    const trials = rows.length;
    report[caseId] = {
      trials,
      passedTrials: passed,
      k: trials,
      passAtK: passAtK(passed, trials),
      passHatK: passHatK(passed, trials),
    };
  }
  return report;
}

export function formatRepetition(value: Repetition): string {
  return `${value.trials} trials · pass@${value.k} ${value.passAtK.toFixed(2)} · pass^${value.k} ${value.passHatK.toFixed(2)}`;
}

export function formatRepetitionSummary(artifact: unknown): string | null {
  const byCase = repetitionsByCase(artifact);
  if (!byCase) {
    return null;
  }
  return Object.entries(byCase)
    .map(([caseId, value]) => `${caseId} ${formatRepetition(value)}`)
    .join("; ");
}

function trialPassed(row: TrialRow): boolean {
  if (Array.isArray(row.grades) && row.grades.length > 0) {
    return row.grades.every((grade) => {
      if (typeof grade !== "object" || grade === null) {
        return false;
      }
      const item = grade as { status?: unknown; soft?: unknown };
      return item.soft === true || item.status === "pass";
    });
  }
  return row.passed === true;
}

export function passAtK(passed: number, total: number, k = total): number {
  if (total - passed < k) {
    return 1;
  }
  return 1 - comb(total - passed, k) / comb(total, k);
}

export function passHatK(passed: number, total: number, k = total): number {
  if (passed < k) {
    return 0;
  }
  return comb(passed, k) / comb(total, k);
}

function comb(n: number, k: number): number {
  if (k < 0 || k > n) {
    return 0;
  }
  let result = 1;
  for (let i = 1; i <= k; i += 1) {
    result = (result * (n - k + i)) / i;
  }
  return result;
}
