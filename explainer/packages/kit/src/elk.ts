import ELK from "elkjs/lib/elk.bundled.js";
import type { ElkNode } from "elkjs/lib/elk-api";

export type { ElkNode };

const elk = new ELK();

/**
 * Layered graph layout (Eclipse Layout Kernel). Asynchronous, so figures never
 * call it at render time: scripts/layout.ts runs it once and the resulting
 * coordinates are stored in data/layouts/*.json next to any art-directed
 * overrides.
 */
export async function layoutGraph(graph: ElkNode): Promise<ElkNode> {
  return elk.layout(graph);
}

export const DEFAULT_LAYERED = {
  "elk.algorithm": "layered",
  "elk.direction": "RIGHT",
  "elk.layered.spacing.nodeNodeBetweenLayers": "90",
  "elk.spacing.nodeNode": "46",
  "elk.edgeRouting": "SPLINES",
  "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES",
} as const;
