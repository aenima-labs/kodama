import {
  Art,
  Block,
  C,
  COLUMN_HEAD_H,
  Column,
  F,
  FIG_H,
  FIG_W,
  GRID,
  Label,
  Path,
  Stage,
  alpha,
  mix,
  colX,
  pt,
  defineFigure,
  easeCubicOut,
  seg,
  stagger,
  type ColumnSpec,
  type FigureProps,
} from "@explainer/kit";
import { Sources, box } from "./schematic";

const KEPT: ColumnSpec = {
  heading: "Kept true",
  tagline: "It improves itself.",
  rows: [
    { title: "Conflicts resolved", sub: "When two accounts clash, the newer belief wins and the change is kept." },
    { title: "Gaps named", sub: "What was never told becomes a page too, so the guide knows its limits." },
    { title: "Links grown", sub: "People, events and associations are joined as they surface." },
  ],
};

const FOUND: ColumnSpec = {
  heading: "Found fast",
  tagline: "Four ways in.",
  rows: [
    { title: "Catalogue and index", sub: "Every page listed, as in an encyclopedia." },
    { title: "Keyword search", sub: "BM25: exact names, places and words." },
    { title: "Meaning search", sub: "Vectors: the same idea in other words." },
    { title: "Graph search", sub: "Events, relationships, private associations." },
  ],
};

type Kind = "overview" | "person" | "event" | "place" | "theme" | "gap";

/** Pages of Aina's starter memorome (data/memorome-aino.json), placed by hand in the middle column. */
const NODES: Record<string, { label: string; x: number; y: number; kind: Kind }> = {
  overview: { label: "Life overview", x: 832, y: 33, kind: "overview" },
  family: { label: "Family", x: 650, y: 131, kind: "theme" },
  succession: { label: "Why Kaisa?", x: 832, y: 131, kind: "gap" },
  loyalty: { label: "Loyalty", x: 990, y: 131, kind: "theme" },
  elias: { label: "Elias, her husband", x: 690, y: 238, kind: "person" },
  meeting: { label: "Meeting Elias", x: 990, y: 238, kind: "event" },
  cottage: { label: "Summer cottage", x: 680, y: 369, kind: "event" },
  offer: { label: "The 2009 offer", x: 990, y: 385, kind: "event" },
  lake: { label: "Lake Pyhäjärvi", x: 680, y: 500, kind: "place" },
  mill: { label: "The mill", x: 990, y: 500, kind: "place" },
};

/** Links between pages; `via` routes a link around the pages in its way. */
const EDGES: { from: string; to: string; via?: [number, number][] }[] = [
  { from: "overview", to: "elias" },
  { from: "overview", to: "loyalty" },
  { from: "overview", to: "family" },
  { from: "overview", to: "offer", via: [[1050, 38], [1084, 148], [1084, 312]] },
  { from: "family", to: "elias" },
  { from: "elias", to: "meeting" },
  { from: "cottage", to: "elias" },
  { from: "cottage", to: "lake" },
  { from: "offer", to: "mill" },
];

/** The donor's own association: no shared words, recalled together. */
const PRIVATE: [string, string] = ["meeting", "cottage"];

const KIND_FILL: Record<Kind, string> = {
  overview: C.moss,
  person: C.paperWarm,
  event: mix(C.goldTan, C.parchment, 0.45),
  place: C.paperWarm,
  theme: C.paperLight,
  gap: "transparent",
};

const COLS_H = 566;
const SOURCES = box(0, 590, FIG_W, FIG_H - 590);

const pillW = (label: string) => Math.round(label.length * 10.4 + 36);

function Memorome({ t }: FigureProps) {
  const edge = (k: number) => stagger(t, 0.2, 1.4, k, EDGES.length, 0.4);
  const node = (k: number) => stagger(t, 0, 1.2, k, Object.keys(NODES).length, 0.4);
  const assoc = seg(t, 1.2, 1.8, easeCubicOut);
  const keptHead = seg(t, 1.8, 2.4, easeCubicOut);
  const keptRow = (i: number) => stagger(t, 2.0, 3.2, i, KEPT.rows.length, 0.45);
  const foundHead = seg(t, 3.2, 3.8, easeCubicOut);
  const foundRow = (i: number) => stagger(t, 3.4, 4.8, i, FOUND.rows.length, 0.45);
  const sources = seg(t, 4.8, 5.4, easeCubicOut);

  const [pa, pb] = PRIVATE.map((id) => NODES[id]!);
  const mx = (pa!.x + pb!.x) / 2;
  const my = (pa!.y + pb!.y) / 2;

  return (
    <Stage>
      <Art>
        {EDGES.map((e, k) => {
          const a = NODES[e.from]!;
          const b = NODES[e.to]!;
          const pts = [pt(a.x, a.y), ...(e.via ?? []).map(([x, y]) => pt(x, y)), pt(b.x, b.y)];
          return <path key={k} d={(e.via ? Path.through(pts) : Path.line(pts[0]!, pts[1]!)).d()} fill="none" stroke={C.ochre} strokeWidth={2} opacity={0.75 * edge(k)} />;
        })}
        <line x1={NODES.family!.x + 40} y1={NODES.family!.y} x2={NODES.succession!.x - 60} y2={NODES.succession!.y} stroke={C.ochre} strokeWidth={1.8} strokeDasharray="3 7" opacity={0.8 * assoc} />
        <g opacity={assoc}>
          <path d={`M${pa!.x} ${pa!.y} Q ${mx} ${my + 40} ${pb!.x} ${pb!.y}`} fill="none" stroke={C.oxblood} strokeWidth={3} strokeDasharray="2 8" strokeLinecap="round" />
          <Label x={mx + 30} y={my + 54} size={16} anchor="middle" color={C.oxblood}>
            kitchen radio
          </Label>
        </g>
        {Object.entries(NODES).map(([id, n], k) => {
          const w = pillW(n.label);
          const dark = n.kind === "overview";
          return (
            <g key={id} opacity={node(k)}>
              <rect
                x={n.x - w / 2}
                y={n.y - 22}
                width={w}
                height={44}
                rx={6}
                fill={KIND_FILL[n.kind]}
                stroke={dark ? "none" : C.ochre}
                strokeWidth={1.8}
                strokeDasharray={n.kind === "gap" ? "6 5" : undefined}
              />
              <text x={n.x} y={n.y + 7} textAnchor="middle" fontFamily={F.serif} fontSize={19} fontWeight={600} fill={dark ? C.parchment : C.moss} fontStyle={n.kind === "gap" ? "italic" : undefined}>
                {n.label}
              </text>
            </g>
          );
        })}
      </Art>
      {[
        { spec: KEPT, x: 0, head: keptHead, rowShow: keptRow },
        { spec: FOUND, x: colX(2), head: foundHead, rowShow: foundRow },
      ].map((side) => (
        <Block key={side.spec.heading} x={side.x} y={0} w={GRID.col} h={COLS_H}>
          <Column spec={side.spec} w={GRID.col} h={COLS_H} rowH={Math.floor((COLS_H - COLUMN_HEAD_H) / side.spec.rows.length)} head={side.head} rowShow={side.rowShow} />
        </Block>
      ))}
      <Sources b={SOURCES} title="Where the term comes from" show={sources}>
        <i>Memorome</i>: “the entire collection of memories from an individual lifetime”, by analogy with the genome. Xiao, Deshpande, Mahesh, Madan & Kreiman,{" "}
        <i>Memory is Not Search</i> (2026). Kept as a wiki an LLM maintains: Karpathy, <i>LLM Wiki</i> (2026).
      </Sources>
    </Stage>
  );
}

export const memoromeFigure = defineFigure({
  id: "memorome",
  eyebrow: "How · The memorome",
  title: "An encyclopedia of one life",
  caption: "Pages from Aina's memorome, our example donor. The dotted red link is an association only she made.",
  notes:
    "What a memorome is. It is the donor's whole memory corpus, structured like an encyclopedia: a page for every person, place, event and theme, linked to each other, with a life overview at the front. The middle is a piece of Aina's memorome, our example donor. Two kinds of instruments come with it. On the left, the ones that keep it true: when two accounts clash, the conflict is resolved and the change is kept rather than overwritten; what was never told becomes a page of its own, a named gap, so the guide knows its limits instead of guessing, like why she chose Kaisa as her successor, which she keeps private; and links are added as people, events and associations surface. On the right, the ones that find things fast: a catalogue and index, like the front of an encyclopedia; keyword search, BM25, for exact names and places; meaning search over vectors for the same idea in other words; and graph search along events, relationships and private associations. The dotted red link is the one to point at: when the radio in the cottage kitchen plays a waltz, Aina is nineteen again, at the dance where she met Elias. No search engine would connect those two pages; only she could, so we store it. The term memorome is from Xiao, Deshpande, Mahesh, Madan and Kreiman, Memory is Not Search, an Engramme position paper from 2026: the entire collection of memories from one lifetime, by analogy with the genome. Keeping it as markdown pages that a language model writes and lints follows Andrej Karpathy's LLM Wiki note of 2026.",
  theme: "plate",
  duration: 5.4,
  steps: [
    { id: "pages", label: "the pages", to: 1.8 },
    { id: "kept", label: "kept true", to: 3.2 },
    { id: "found", label: "found fast", to: 5.4 },
  ],
  facts: [],
  Component: Memorome,
});
