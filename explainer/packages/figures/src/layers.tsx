import { Art, C, Flow, Glyph, Label, Mono, Path, Serif, Stage, Thread, alpha, defineFigure, easeCubicOut, pt, seg, stagger, type FigureProps } from "@explainer/kit";
import { Node, box, left, right } from "./schematic";

const LANE = 170;
const CARD_H = 150;
const laneY = (i: number) => i * LANE + (LANE - CARD_H) / 2;
const laneMid = (i: number) => i * LANE + LANE / 2;

const CAPTURED: { code: string; name: string; line: string }[] = [
  { code: "L0", name: "Redlines", line: "The ethical framework, signed in life." },
  { code: "L1", name: "Calibration", line: "Five psychometric instruments." },
  { code: "L2", name: "Artefacts", line: "Photos, video, voice and documents." },
  { code: "L3", name: "Interview", line: "Guided sessions, in their own words." },
];

const IN_W = 470;
const capturedBox = (i: number) => box(0, laneY(i), IN_W, CARD_H);
const GUARD = box(620, laneY(0), 480, CARD_H);
const MEMO = box(620, laneY(1), 480, 3 * LANE - (LANE - CARD_H));
const TALK = box(1240, laneY(0), 424, 4 * LANE - (LANE - CARD_H));

/** How each captured layer enters the memorome. */
const INTO = ["calibrates", "indexed into", "compiled into"];
const INTO_Y = [MEMO.y + 70, MEMO.y + MEMO.h / 2, MEMO.y + MEMO.h - 70];

/** A small page graph inside the memorome card: the pages and their links. */
const PAGES = [pt(700, 470), pt(790, 420), pt(880, 480), pt(980, 430), pt(750, 560), pt(860, 590), pt(1010, 560)];
const LINKS: [number, number][] = [[0, 1], [1, 2], [2, 3], [0, 4], [4, 5], [2, 5], [5, 6], [3, 6]];

function Layers({ t }: FigureProps) {
  const lane = (i: number) => stagger(t, 0, 1.6, i, 4, 0.5);
  const guard = seg(t, 1.6, 2.3, easeCubicOut);
  const memo = seg(t, 2.0, 2.8, easeCubicOut);
  const inWire = (i: number) => seg(t, 1.8 + i * 0.2, 2.6 + i * 0.2);
  const talk = seg(t, 3.0, 3.8, easeCubicOut);
  const outWire = seg(t, 3.4, 4.2);
  const graph = seg(t, 2.6, 3.4, easeCubicOut);

  const read = Path.line(right(MEMO), pt(TALK.x, MEMO.y + MEMO.h / 2));
  const guards = Path.line(right(GUARD), pt(TALK.x, laneMid(0)));

  return (
    <Stage>
      {CAPTURED.map((l, i) => (
        <Node key={l.code} b={capturedBox(i)} kicker={l.code} title={l.name} show={lane(i)} center>
          {l.line}
        </Node>
      ))}

      <Node b={GUARD} kicker="A backthought, always on" title="The guardian" icon="shield" show={guard}>
        Grades where the talk is heading.
      </Node>
      <Node b={MEMO} kicker="An encyclopedia of one life" title="The memorome" icon="book" show={memo} pad="24px 28px">
        Pages on people, events, themes and gaps, written and linked by Kodama.
      </Node>
      <Node b={TALK} tone="accent" kicker="With the designated heirs" title="The conversation" icon="wave" show={talk} pad="28px 30px">
        <div style={{ marginTop: 12 }}>Reads and cites only the memorome.</div>
        <div style={{ marginTop: 18 }}>The guardian sets its limits, and can take over its briefing.</div>
      </Node>

      <Art>
        <g opacity={graph}>
          {LINKS.map(([a, b], k) => (
            <line key={k} x1={PAGES[a]!.x} y1={PAGES[a]!.y} x2={PAGES[b]!.x} y2={PAGES[b]!.y} stroke={C.ochre} strokeWidth={1.6} opacity={0.7} />
          ))}
          {PAGES.map((p, k) => (
            <rect key={k} x={p.x - 16} y={p.y - 20} width={32} height={40} rx={3} fill={C.parchment} stroke={C.moss} strokeWidth={2} />
          ))}
        </g>

        <Thread path={Path.line(right(capturedBox(0)), left(GUARD))} u={inWire(0)} color={C.oxblood} width={2.5} arrow />
        <Label x={545} y={laneMid(0) - 14} size={16} anchor="middle" color={C.oxblood} opacity={inWire(0)}>
          enforced by
        </Label>
        {[1, 2, 3].map((i, k) => (
          <g key={i}>
            <Thread path={Path.between(right(capturedBox(i)), pt(MEMO.x, INTO_Y[k]!))} u={inWire(i)} color={C.ochre} width={2.5} arrow />
            <Label x={545} y={(laneMid(i) + INTO_Y[k]!) / 2 - 16} size={16} anchor="middle" opacity={inWire(i)}>
              {INTO[k]!}
            </Label>
          </g>
        ))}

        <Thread path={guards} u={outWire} color={C.oxblood} width={2.5} arrow />
        <Label x={1170} y={laneMid(0) - 14} size={16} anchor="middle" color={C.oxblood} opacity={outWire}>
          guards
        </Label>
        <Thread path={read} u={outWire} color={C.moss} width={5} arrow />
        {outWire >= 1 && <Flow path={read} t={t} color={C.moss} r={5} count={2} to={0.85} />}
        <Label x={1170} y={MEMO.y + MEMO.h / 2 - 18} size={16} anchor="middle" opacity={outWire}>
          read, cited
        </Label>

        {/* an exchange in the conversation card: a question, and an answer that carries its page */}
        <g opacity={outWire}>
          <line x1={TALK.x + 30} y1={420} x2={TALK.x + TALK.w - 30} y2={420} stroke={alpha(C.oxbloodInk, 0.35)} strokeWidth={1} />
          <Glyph name="person" x={TALK.x + 48} y={470} size={34} color={C.oxbloodHead} />
          <Serif x={TALK.x + 82} y={478} size={21} italic color={C.oxbloodInk}>
            “How did she meet Elias?”
          </Serif>
          <Glyph name="wave" x={TALK.x + 48} y={545} size={34} color={C.oxbloodHead} />
          <Serif x={TALK.x + 82} y={540} size={21} color={C.parchment} lh={1.4}>
            {"At a dance in Tampere,\nin 1972."}
          </Serif>
          <Mono x={TALK.x + 82} y={622} size={16} color={C.oxbloodHead}>
            events/meeting-elias.md
          </Mono>
        </g>
      </Art>
    </Stage>
  );
}

export const layers = defineFigure({
  id: "layers",
  eyebrow: "How · Four layers, implemented",
  title: "Four layers in. Only one is spoken from.",
  caption: "Only the memorome is read in conversation. The other layers shape it, or guard it.",
  notes:
    "The final deck shows the four layers we capture in life. This is how each one is built into the product. L0, the redlines, is the ethical framework the donor signs; it is enforced by the guardian, a backthought that runs all the time and grades where the conversation is heading. L1, calibration, is five psychometric instruments; they are the lens the memorome is compiled through. L2, the artefacts, photos, video, voice and documents, are indexed into the memorome's pages. L3, the interview, is what the memorome is mostly written from. The point of the slide is the right-hand side: the conversation with the heirs reads and cites only the memorome. None of the raw layers reaches the listener directly. The guardian is the one other thing that touches the conversation, and it can take over the briefing when it needs to.",
  theme: "plate",
  duration: 4.2,
  steps: [
    { id: "captured", label: "captured in life", to: 1.6 },
    { id: "built", label: "how each is built in", to: 3.4 },
    { id: "spoken", label: "what is spoken from", to: 4.2 },
  ],
  facts: [],
  Component: Layers,
});
