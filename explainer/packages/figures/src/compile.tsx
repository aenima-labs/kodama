import {
  Art,
  Block,
  C,
  ColumnHead,
  Flow,
  Glyph,
  Path,
  Serif,
  Stage,
  Thread,
  defineFigure,
  easeCubicOut,
  pt,
  seg,
  stagger,
  type FigureProps,
  type GlyphName,
} from "@explainer/kit";
import { page } from "./data";
import { Node, box, bottom, left, right, top } from "./schematic";

const HEAD_H = 96;
const BODY_Y = 116;

const RAW: { code: string; title: string; line: string; icon: GlyphName }[] = [
  { code: "L3", title: "Interview transcripts", line: "Every session, as spoken.", icon: "mic" },
  { code: "L2", title: "Voice recordings", line: "The voice itself.", icon: "wave" },
  { code: "L2", title: "Photos and video", line: "Captioned with the donor.", icon: "photo" },
  { code: "L2", title: "Letters and documents", line: "As they were given.", icon: "letter" },
  { code: "L1", title: "Instrument answers", line: "Five questionnaires.", icon: "check" },
];
const RAW_W = 440;
const RAW_H = 100;
const RAW_GAP = (680 - BODY_Y - RAW.length * RAW_H) / (RAW.length - 1);
const rawBox = (i: number) => box(0, BODY_Y + i * (RAW_H + RAW_GAP), RAW_W, RAW_H);

const MID_X = 560;
const MID_W = 480;
const LENS = box(MID_X, BODY_Y, MID_W, 206);
const MEMORIZER = box(MID_X, 380, MID_W, 160);

const OUT_X = 1150;
const OUT_W = 1664 - OUT_X;
const PAGE_GAP = 14;
const PAGE_W = (OUT_W - PAGE_GAP) / 2;
const PAGE_H = (680 - BODY_Y - 2 * PAGE_GAP) / 3;
const pageBox = (i: number) => box(OUT_X + (i % 2) * (PAGE_W + PAGE_GAP), BODY_Y + Math.floor(i / 2) * (PAGE_H + PAGE_GAP), PAGE_W, PAGE_H);

const COMPILED: { kicker: string; title: string; line: string; gap?: boolean }[] = [
  { kicker: "People", title: page("entities/elias-kaarnisto").title, line: "Her husband, and all that links to him." },
  { kicker: "Events", title: page("events/meeting-elias").title, line: "A dance in Tampere, in 1972." },
  { kicker: "Themes", title: "Loyalty", line: "A value she returned to, with examples." },
  { kicker: "Voice", title: "How she speaks", line: "Her phrases, her humour, how she tells a story." },
  { kicker: "What follows", title: "Implications", line: "Inferred from what she said, and marked so." },
  { kicker: "A named gap", title: "Why Kaisa", line: "Kept private by her. The guide will not guess.", gap: true },
];

function Compile({ t }: FigureProps) {
  const head = (c: number) => seg(t, c * 1.4, c * 1.4 + 0.6, easeCubicOut);
  const raw = (i: number) => stagger(t, 0.2, 1.4, i, RAW.length, 0.45);
  const lens = seg(t, 1.6, 2.2, easeCubicOut);
  const memorizer = seg(t, 2.0, 2.6, easeCubicOut);
  const inWire = seg(t, 2.2, 2.9);
  const loop = seg(t, 2.6, 3.0, easeCubicOut);
  const pageIn = (i: number) => stagger(t, 3.0, 4.2, i, COMPILED.length, 0.45);
  const outWire = seg(t, 2.8, 3.4);

  const feeds = RAW.map((_, i) => Path.between(right(rawBox(i)), left(MEMORIZER, 0.2 + (0.6 * i) / (RAW.length - 1))));
  const outs = [0, 1, 2].map((r) => Path.between(right(MEMORIZER), left(pageBox(r * 2))));

  return (
    <Stage>
      <Art>
        {feeds.map((p, i) => (
          <Thread key={i} path={p} u={inWire} color={C.ochre} width={2} />
        ))}
        {inWire >= 1 && feeds.map((p, i) => <Flow key={i} path={p} t={t} color={C.ochre} r={4} count={1} phase={i * 0.21} />)}
        <Thread path={Path.line(bottom(LENS), top(MEMORIZER))} u={inWire} color={C.ochre} width={3} arrow />
        {outs.map((p, i) => (
          <Thread key={i} path={p} u={outWire} color={C.moss} width={2.5} arrow />
        ))}
        <g opacity={loop}>
          <Glyph name="loop" x={MID_X + 28} y={614} size={36} color={C.ochre} />
          <Serif x={MID_X + 60} y={606} size={21} italic tone="soft" lh={1.4}>
            {"Runs again with every new session,\nand whenever the models improve."}
          </Serif>
        </g>
      </Art>

      <Block x={0} y={0} w={RAW_W}>
        <ColumnHead heading="The raw record" tagline="Kept as given. Never edited." h={HEAD_H} show={head(0)} />
      </Block>
      <Block x={MID_X} y={0} w={MID_W}>
        <ColumnHead heading="Compiling" tagline="Read through who the donor is." h={HEAD_H} show={head(1)} />
      </Block>
      <Block x={OUT_X} y={0} w={OUT_W}>
        <ColumnHead heading="The memorome" tagline="Linked pages, kept current." h={HEAD_H} show={head(2)} />
      </Block>

      {RAW.map((r, i) => (
        <Node key={r.title} b={rawBox(i)} icon={r.icon} title={r.title} show={raw(i)} pad="14px 20px" center>
          <span style={{ color: C.ochre, fontWeight: 600, marginRight: 10 }}>{r.code}</span>
          {r.line}
        </Node>
      ))}

      <Node b={LENS} kicker="L1 · Calibration" title="The donor's profile" icon="eye" show={lens}>
        How they reason, what they value, how they relate: the lens every page is written through.
      </Node>
      <Node b={MEMORIZER} tone="dark" kicker="A background process" title="The memorizer" icon="loop" show={memorizer}>
        Reads every source. Writes, links and corrects the pages.
      </Node>

      {COMPILED.map((c, i) => (
        <Node key={c.kicker} b={pageBox(i)} kicker={c.kicker} dashed={c.gap} show={pageIn(i)} pad="16px 20px">
          <div style={{ fontWeight: 600, color: C.moss, marginBottom: 4 }}>{c.title}</div>
          {c.line}
        </Node>
      ))}
    </Stage>
  );
}

export const compile = defineFigure({
  id: "compile",
  eyebrow: "How · Compiling the memorome",
  title: "Raw stays untouched. Meaning is compiled.",
  caption: "Builds on complementary learning systems: a fast store of experience, a slow one that consolidates it. Kumaran, Hassabis & McClelland (2016).",
  notes:
    "How the layers become a memorome. On the left is the raw record: interview transcripts from L3, voice recordings, photos, video, letters and documents from L2, and the answers to the L1 instruments. It is kept exactly as given and never edited. In the middle, the memorizer, a background process, reads every source and writes linked pages. It does not read neutrally: the donor's L1 profile, how they reason, what they value and how they relate to people, is the lens every page is written through, so the same sentence from two different people can be understood differently. On the right are the compiled pages, using Aino, our example donor: people, events, themes, how she speaks, what follows from what she said, always marked as inferred, and named gaps, the things she never told us or chose to keep private. Because the raw record is never touched, the memorome can be compiled again with every new session and whenever the models improve. The split follows complementary learning systems theory, as updated by Kumaran, Hassabis and McClelland in Trends in Cognitive Sciences, 2016: intelligent agents need a fast store for the specifics of experience and a slow one that consolidates it into structured knowledge, by replaying it. The raw record is the fast store; the memorizer replays it into the compiled memorome.",
  theme: "plate",
  duration: 4.2,
  steps: [
    { id: "raw", label: "the raw record", to: 1.4 },
    { id: "compile", label: "compiling", to: 3.0 },
    { id: "pages", label: "the pages", to: 4.2 },
  ],
  facts: ["raw_immutable"],
  Component: Compile,
});
