/** Duration labels that stay readable from nanoseconds to seconds. */
export function formatDuration(ns: number): string {
  if (!Number.isFinite(ns) || ns < 0) {
    return "-";
  }
  if (ns < 1_000) {
    return `${ns}ns`;
  }
  if (ns < 1_000_000) {
    return `${(ns / 1_000).toFixed(ns < 10_000 ? 1 : 0)}\u00b5s`;
  }
  if (ns < 1_000_000_000) {
    return `${(ns / 1_000_000).toFixed(ns < 10_000_000 ? 2 : 1)}ms`;
  }
  return `${(ns / 1_000_000_000).toFixed(2)}s`;
}

export function formatTokens(input: number | null, output: number | null): string {
  if (input === null && output === null) {
    return "";
  }
  return `${input ?? 0} \u2192 ${output ?? 0}`;
}
