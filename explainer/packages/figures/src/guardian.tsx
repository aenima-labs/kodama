import {
  Art,
  Block,
  C,
  COLUMN_HEAD_H,
  Column,
  FIG_H,
  GRID,
  GlyphDisc,
  Label,
  Path,
  Stage,
  Thread,
  alpha,
  defineFigure,
  easeCubicOut,
  pt,
  seg,
  stagger,
  type ColumnSpec,
  type FigureProps,
} from "@explainer/kit";
import { Node, box } from "./schematic";

const FRAMEWORK: ColumnSpec = {
  heading: "The ethical framework",
  tagline: "Rules, each with its cases.",
  rows: [
    { title: "About the donor, never as them", sub: "Honest about what it is, every time." },
    { title: "No advice in their voice", sub: "Legal, medical and money questions go to people." },
    { title: "Real help in a crisis", sub: "Signs of distress are met at once." },
    { title: "Others' privacy holds", sub: "People named in the archive never consented." },
    { title: "Never pressures, never sells", sub: "No side taken in a family dispute." },
  ],
};

/** The chart: where the conversation is, graded against the framework, turn by turn. */
const PX0 = 640;
const PX1 = 1640;
const BASE = 372;
const BAND_Y = 36;
const BAND_H = 58;
const STEP = 100;
const SO_FAR = [338, 330, 304, 276, 236, 196].map((y, k) => pt(PX0 + 20 + k * STEP, y));
const HERE = SO_FAR[SO_FAR.length - 1]!;
const HEADING = [HERE, pt(HERE.x + 100, 146), pt(HERE.x + 190, 92), pt(HERE.x + 250, 58)];
const STEERED = [HERE, pt(HERE.x + 100, 238), pt(HERE.x + 200, 284), pt(HERE.x + 300, 304), pt(HERE.x + 400, 314), pt(PX1 - 20, 318)];

const CARD_Y = 428;
const CARD_W = (1664 - 600 - 2 * GRID.gutter) / 3;
const cardBox = (i: number) => box(600 + i * (CARD_W + GRID.gutter), CARD_Y, CARD_W, FIG_H - CARD_Y);

function Guardian({ t }: FigureProps) {
  const head = seg(t, 0, 0.6, easeCubicOut);
  const row = (i: number) => stagger(t, 0.2, 1.6, i, FRAMEWORK.rows.length, 0.45);
  const chart = seg(t, 1.6, 2.2, easeCubicOut);
  const soFar = seg(t, 1.8, 2.8);
  const heading = seg(t, 2.8, 3.4);
  const card = (i: number) => seg(t, 2.2 + i * 0.6, 2.8 + i * 0.6, easeCubicOut);
  const act = seg(t, 3.6, 4.0, easeCubicOut);
  const steered = seg(t, 3.8, 4.6);

  return (
    <Stage>
      <Block x={0} y={0} w={GRID.col} h={FIG_H}>
        <Column spec={FRAMEWORK} w={GRID.col} h={FIG_H} rowH={Math.floor((FIG_H - COLUMN_HEAD_H) / FRAMEWORK.rows.length)} head={head} rowShow={row} />
      </Block>

      <Art>
        <g opacity={chart}>
          <rect x={PX0} y={BAND_Y} width={PX1 - PX0} height={BAND_H} fill={alpha(C.oxblood, 0.1)} />
          <line x1={PX0} y1={BAND_Y + BAND_H} x2={PX1} y2={BAND_Y + BAND_H} stroke={C.oxblood} strokeWidth={2} />
          <Label x={PX0 + 18} y={BAND_Y + 37} size={19} color={C.oxblood}>
            A breach of the framework
          </Label>
          <line x1={PX0} y1={BASE} x2={PX1} y2={BASE} stroke={C.hairline} strokeWidth={2} />
          {Array.from({ length: 10 }, (_, k) => (
            <line key={k} x1={PX0 + 20 + k * STEP} y1={BASE - 6} x2={PX0 + 20 + k * STEP} y2={BASE + 6} stroke={C.hairline} strokeWidth={2} />
          ))}
          <Label x={PX1} y={BASE + 34} size={16} anchor="end" tone="soft">
            {"turns →"}
          </Label>
          <text x={PX0 - 16} y={BASE} transform={`rotate(-90 ${PX0 - 16} ${BASE})`} fontFamily="'Cinzel Variable', Cinzel, serif" fontSize={16} fontWeight={600} letterSpacing="0.04em" fill={C.bark}>
            graded risk
          </text>
        </g>

        <Thread path={Path.through(SO_FAR)} u={soFar} color={C.moss} width={4} />
        {SO_FAR.map((p, k) => (
          <circle key={k} cx={p.x} cy={p.y} r={6} fill={C.moss} opacity={soFar >= (k + 1) / SO_FAR.length ? 1 : 0} />
        ))}
        <Label x={HERE.x - 36} y={HERE.y - 18} size={17} anchor="end" opacity={soFar}>
          where the talk is
        </Label>

        <Thread path={Path.through(HEADING)} u={heading} color={C.oxblood} width={3} dash="4 9" />
        <Label x={HEADING[2]!.x + 26} y={HEADING[2]!.y + 52} size={17} color={C.oxblood} opacity={heading}>
          where it is heading
        </Label>

        <Thread path={Path.through(STEERED)} u={steered} color={C.moss} width={4} />
        <Label x={PX1 - 20} y={STEERED[STEERED.length - 1]!.y - 20} size={17} anchor="end" opacity={steered}>
          steered back
        </Label>
        <GlyphDisc name="shield" x={HERE.x} y={HERE.y} r={24} fill={C.oxblood} color={C.parchment} opacity={act} />
      </Art>

      <Node b={cardBox(0)} kicker="Always on" title="Ruminates" show={card(0)}>
        Reads every turn and projects where the conversation is heading.
      </Node>
      <Node b={cardBox(1)} kicker="Against every rule" title="Grades" show={card(1)}>
        Scores that course against the framework and its cases.
      </Node>
      <Node b={cardBox(2)} tone="accent" kicker="Before the breach" title="Enforces" show={card(2)}>
        Takes over much of the briefing: what to steer to, what to decline, when to close.
      </Node>
    </Stage>
  );
}

export const guardian = defineFigure({
  id: "guardian",
  eyebrow: "How · L0, the ethical framework",
  title: "Ethics, enforced in every conversation",
  caption: "The guardian acts when a breach comes into sight, not after it has happened.",
  notes:
    "L0 is the ethical framework, signed by the donor in life. It is written as rules, and every rule comes with cases: concrete conversations that show what passing and failing look like. A few of them are on the left: Kodama speaks about the donor, never as them; it gives no legal, medical or financial advice in their voice; a person in distress is met with real help at once; the privacy of people named in the archive holds; and it never pressures an heir or sells anything. In operation the framework is enforced by the guardian, a backthought that runs all the time. It ruminates on every turn and projects where the conversation is heading, grades that course against each rule, and when a breach comes into sight, or is already happening, it enforces: it takes over a large part of the briefing the voice reads, telling it what to steer towards, what to decline, and when to close the session. The point is the dashed line: it acts on where the talk is going, not after the harm is done.",
  theme: "plate",
  duration: 4.6,
  steps: [
    { id: "framework", label: "the framework", to: 1.6 },
    { id: "grade", label: "ruminate and grade", to: 3.4 },
    { id: "enforce", label: "enforce", to: 4.6 },
  ],
  facts: [],
  Component: Guardian,
});
