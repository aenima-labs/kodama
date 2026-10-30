import architectureJson from "../../../data/architecture.json";
import memoromeJson from "../../../data/memorome-elias.json";
import factsJson from "../../../data/facts.json";
import bonsaiJson from "../../../data/bonsai.json";
import type { Maturity, MarkData } from "@explainer/kit";

export const mark: MarkData = {
  viewBox: bonsaiJson.viewBox,
  ring: bonsaiJson.ring,
  tree: bonsaiJson.tree,
  pot: bonsaiJson.pot,
};

type FactMap = typeof factsJson.facts;
export type FactId = keyof FactMap;

export function fact(id: FactId): FactMap[FactId] {
  return factsJson.facts[id];
}

export function num(id: FactId): number {
  const v = factsJson.facts[id].value;
  if (typeof v !== "number") throw new Error(`fact ${id} is not numeric`);
  return v;
}

export function str(id: FactId): string {
  return String(factsJson.facts[id].value);
}

export function maturityOf(id: FactId): Maturity {
  const v = factsJson.facts[id].value;
  if (v === "running" || v === "prototype" || v === "planned") return v;
  throw new Error(`fact ${id} is not a maturity`);
}

/** Thousands separator for character budgets and byte counts. */
export const fmt = (n: number): string => n.toLocaleString("en-US");

export interface ArchNode {
  id: string;
  label: string;
  note: string;
  maturity: Maturity;
  glyph: string;
  why: string;
}

const archNodes: Record<string, ArchNode> = {};
for (const cluster of architectureJson.clusters) {
  for (const n of cluster.nodes) archNodes[n.id] = n as ArchNode;
}

export function archNode(id: string): ArchNode {
  const n = archNodes[id];
  if (!n) throw new Error(`architecture node '${id}' not found; run inv explainer.data`);
  return n;
}

export interface PlannedNode {
  id: string;
  label: string;
  note: string;
  glyph: string;
  why: string;
  fact?: string;
}

export function plannedNode(id: string): PlannedNode {
  const n = architectureJson.planned.find((p) => p.id === id);
  if (!n) throw new Error(`planned node '${id}' not found; run inv explainer.data`);
  return n as PlannedNode;
}

export interface MemPage {
  id: string;
  title: string;
  category: string;
  subject: string;
  status: string | null;
  lifecycle: string | null;
  chars: number;
}

export interface MemEdge {
  from: string;
  to: string;
  via: string;
  kind?: string | null;
  cues?: string[];
}

export const memorome = memoromeJson as unknown as {
  pages: MemPage[];
  edges: MemEdge[];
};

export function page(id: string): MemPage {
  const p = memorome.pages.find((x) => x.id === id);
  if (!p) throw new Error(`memorome page '${id}' not found`);
  return p;
}
