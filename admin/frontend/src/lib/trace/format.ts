type ChildSpan = {
  start_offset_ns: number;
  duration_ns: number;
};

/** Parent duration minus the union of child intervals clipped to the parent. */
export function exclusiveDurationNs(node: ChildSpan & { children: ChildSpan[] }): number {
  const parentStart = node.start_offset_ns;
  const parentEnd = parentStart + node.duration_ns;
  const intervals = node.children
    .map((child) => ({
      start: Math.max(child.start_offset_ns, parentStart),
      end: Math.min(child.start_offset_ns + child.duration_ns, parentEnd),
    }))
    .filter((span) => span.end > span.start)
    .sort((a, b) => a.start - b.start);

  let covered = 0;
  let curStart = 0;
  let curEnd = -1;
  for (const span of intervals) {
    if (curEnd < 0 || span.start > curEnd) {
      if (curEnd >= 0) {
        covered += curEnd - curStart;
      }
      curStart = span.start;
      curEnd = span.end;
    } else if (span.end > curEnd) {
      curEnd = span.end;
    }
  }
  if (curEnd >= 0) {
    covered += curEnd - curStart;
  }
  return Math.max(0, node.duration_ns - covered);
}

export function formatLatency(totalNs: number, selfNs: number): string {
  return `${formatDuration(totalNs)} (${formatDuration(selfNs)})`;
}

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
