/**
 * Ported from Langfuse (MIT), `web/src/features/traces/fns/timeline/viewTransform.ts`
 * at v4.36.0. Copyright 2023-2026 ClickHouse, Inc.
 *
 * Adapted: the time unit is nanoseconds, not milliseconds. Offsets are relative
 * to the session origin so they stay inside Number.MAX_SAFE_INTEGER (absolute
 * unix nano, ~1.7e18, do not).
 */

export type TimeSpan = {
  start: number;
  duration: number;
};

export type Box = { width: number; height: number };

export const MAX_ZOOM_PRECISION_NS = 1_000;

export type ViewTransform = {
  toPx: (ns: number) => number;
  toNs: (px: number) => number;
  pxPerNs: number;
};

const finite = (value: number, fallback: number) =>
  Number.isFinite(value) ? value : fallback;

export const clamp = (value: number, min: number, max: number) =>
  Math.min(Math.max(value, min), max);

export function traceSpaceOf(durationNs: number): TimeSpan {
  return { start: 0, duration: Math.max(finite(durationNs, 0), 0) };
}

export function fitView(space: TimeSpan): TimeSpan {
  return { start: space.start, duration: space.duration };
}

export function clampView(view: TimeSpan, space: TimeSpan): TimeSpan {
  const spaceDuration = Math.max(finite(space.duration, 0), 0);
  const duration = clamp(
    finite(view.duration, spaceDuration),
    Math.min(MAX_ZOOM_PRECISION_NS, spaceDuration),
    spaceDuration,
  );
  const start = clamp(
    finite(view.start, space.start),
    space.start,
    space.start + spaceDuration - duration,
  );
  return { start, duration };
}

export function createViewTransform(view: TimeSpan, box: Box): ViewTransform {
  const width = Math.max(finite(box.width, 0), 0);
  const duration = Math.max(finite(view.duration, 0), 0);
  const pxPerNs = duration > 0 && width > 0 ? width / duration : 0;

  return {
    pxPerNs,
    toPx: (ns) => (finite(ns, view.start) - view.start) * pxPerNs,
    toNs: (px) => (pxPerNs > 0 ? view.start + finite(px, 0) / pxPerNs : view.start),
  };
}

export function zoomToSpan(
  target: TimeSpan,
  space: TimeSpan,
  paddingRatio = 0.1,
): TimeSpan {
  const targetDuration = Math.max(finite(target.duration, 0), 0);
  const padding = Math.max(
    targetDuration * clamp(finite(paddingRatio, 0), 0, 1),
    MAX_ZOOM_PRECISION_NS,
  );
  return clampView(
    {
      start: finite(target.start, space.start) - padding,
      duration: targetDuration + padding * 2,
    },
    space,
  );
}
