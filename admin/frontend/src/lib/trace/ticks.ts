import type { TimeSpan } from "./view-transform";

export const TICK_COUNT = 5;

export type Tick = {
  index: number;
  ns: number;
};

export function ticksForView(view: TimeSpan, tickCount = TICK_COUNT): Tick[] {
  return Array.from({ length: tickCount + 1 }, (_, index) => ({
    index,
    ns: view.start + (view.duration * index) / tickCount,
  }));
}
