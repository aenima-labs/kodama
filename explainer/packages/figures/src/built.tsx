import { Block, Card, FIG_W, GRID, Quote, Stage, colX, defineFigure, stagger, seg, easeCubicOut, type FigureProps } from "@explainer/kit";
import { num } from "./data";

const TILES: { kicker: string; title: string; body: string; accent?: boolean }[] = [
  { kicker: "Apps", title: "Two apps", body: "Donor and listener, on iPhone and the web, from one Flutter codebase." },
  { kicker: "Platform", title: "An operator desk", body: "Register presences, invite families, run evals and read every trace." },
  { kicker: "Safety", title: "A tested safety policy", body: `${num("safety_rule_count")} written rules, each with its own test cases.`, accent: true },
  { kicker: "Memory", title: "A company memory", body: `${num("design_doc_count")} design documents and a glossary every agent must use.` },
  { kicker: "Plan", title: "A living roadmap", body: "Every workstream with its status, and what was deliberately left out." },
  { kicker: "Brand", title: "An identity", body: "Logotype, app icons and two visual themes." },
];

const TILE_H = 214;

function Built({ t }: FigureProps) {
  const tile = (i: number) => stagger(t, 0, 2.4, i, TILES.length, 0.4);
  const line = seg(t, 2.6, 3.4, easeCubicOut);
  return (
    <Stage>
      {TILES.map((c, i) => (
        <Block key={c.title} x={colX(i % 3)} y={Math.floor(i / 3) * (TILE_H + GRID.gutter)} w={GRID.col} h={TILE_H}>
          <Card tone={c.accent ? "accent" : "plain"} kicker={c.kicker} title={c.title} show={tile(i)} style={{ height: "100%" }}>
            {c.body}
          </Card>
        </Block>
      ))}
      <Block x={0} y={2 * TILE_H + 2 * GRID.gutter + 24} w={FIG_W} show={line}>
        <Quote>Built with Cursor agents, under written rules, with people deciding.</Quote>
      </Block>
    </Stage>
  );
}

export const built = defineFigure({
  id: "built",
  eyebrow: "Built with agents · Six months",
  title: "What a small team and its agents built",
  caption: "Counts from the repo: docs/00 to docs/15, and the KDL rules in the safety specification.",
  notes:
    "This is the scale of work a very small team now carries with agents. Read two tiles, not six: the safety policy and the company memory. The safety policy is written as rules in plain English, and each rule has its own test cases that run against the product. The company memory is sixteen design documents and a glossary; every agent must read and use them, which is what keeps six months of agent work consistent. Do not claim a percentage of work done by agents; it is not measured.",
  theme: "plate",
  duration: 3.4,
  steps: [
    { id: "tiles", label: "six tiles", to: 2.4 },
    { id: "how", label: "how", to: 3.4 },
  ],
  facts: ["safety_rule_count", "design_doc_count"],
  Component: Built,
});
