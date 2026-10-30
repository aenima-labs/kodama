import {
  Block,
  C,
  COLUMN_HEAD_H,
  Card,
  Column,
  GRID,
  Stage,
  Stat,
  TYPE,
  colX,
  defineFigure,
  easeCubicOut,
  seg,
  stagger,
  type ColumnSpec,
  type FigureProps,
} from "@explainer/kit";
import { Sources, box } from "./schematic";

/** Her three recorded decisions: data/memorome-starter/donor-aino/compiled/events. */
const DECISIONS: ColumnSpec = {
  heading: "Three decisions",
  tagline: "How she weighs a choice.",
  flow: true,
  rows: [
    { kicker: "1992 · The depression", title: "Paid every supplier", sub: "“You pay what you owe before you pay yourself.”" },
    { kicker: "2009 · A buyer", title: "Declined the offer", sub: "The weaving would have moved abroad. Loyalty above growth." },
    { kicker: "2024 · The successor", title: "Chose her daughter", sub: "Told her son first, in person. Her reasons stay private." },
  ],
};

const COLS_H = 566;
const NOTE = box(0, 590, 1664, 90);

function Aino({ t }: FigureProps) {
  const life = seg(t, 0, 0.8, easeCubicOut);
  const handover = seg(t, 0.6, 1.2, easeCubicOut);
  const head = seg(t, 1.2, 1.8, easeCubicOut);
  const row = (i: number) => stagger(t, 1.4, 2.8, i, DECISIONS.rows.length, 0.45);
  const why = seg(t, 2.8, 3.6, easeCubicOut);
  const quote = seg(t, 3.6, 4.2, easeCubicOut);
  const note = seg(t, 4.2, 4.8, easeCubicOut);

  return (
    <Stage>
      <Block x={colX(0)} y={0} w={GRID.col} h={COLS_H}>
        <Card kicker="Aino Kaarnisto · 73 · Tampere" title="A weaver" show={life} style={{ height: 360 }}>
          A pattern designer until her studio closed in 1985. In 1986 she founded Kaarnisto Kutomo, a linen and wool weaving
          mill: two second-hand looms, and the family home as security for the loan. Forty people work there today.
        </Card>
        <div style={{ marginTop: 40 }}>
          <Stat value="1 January 2027" label="Her daughter Kaisa takes over the mill. Aino retires." show={handover} />
        </div>
      </Block>

      <Block x={colX(1)} y={0} w={GRID.col} h={COLS_H}>
        <Column spec={DECISIONS} w={GRID.col} h={COLS_H} rowH={Math.floor((COLS_H - COLUMN_HEAD_H) / DECISIONS.rows.length)} head={head} rowShow={row} />
      </Block>

      <Block x={colX(2)} y={0} w={GRID.col} h={COLS_H}>
        <Card tone="accent" kicker="Why she agreed" title="The loan papers" show={why} style={{ height: 300 }}>
          When her husband Elias died in 2021, she found the 1986 loan in his desk, every repayment ticked off in his hand. She
          had never asked him whether he was afraid when he signed.
        </Card>
        <div style={{ ...TYPE.lead, fontStyle: "italic", fontSize: 32, marginTop: 34, opacity: quote }}>
          “Kaisa should not have to guess why I did things.”
        </div>
      </Block>

      <Sources b={NOTE} title="A synthetic donor" show={note}>
        Aino is invented for this demo and captured as a real donor would be: four interview sittings, her letters, and the
        L1 instruments. <span style={{ color: C.parchment }}>The slides that follow use her archive; the demo is her guide, live.</span>
      </Sources>
    </Stage>
  );
}

export const aino = defineFigure({
  id: "aino",
  eyebrow: "How · Our example donor",
  title: "Meet Aino, who decided things at the kitchen table",
  caption: "Every answer in the demo comes from her memorome, and cites the page it came from.",
  notes:
    "Before how it works, the person it is about: every slide that follows uses her archive, and the demo is her guide, live. Aino Kaarnisto is 73 and lives in Tampere. She drew patterns for a cotton mill until its design studio closed in 1985, and in 1986 she founded her own weaving mill, Kaarnisto Kutomo, with two second-hand looms and her family home as security for the loan. On the first of January her daughter Kaisa takes it over, and Aino retires. In the middle are three decisions from her archive, because what we preserve is judgement, not memorabilia. In 1992, when her largest customer went bankrupt, she paid every supplier on time and took no salary for fourteen months. In 2009 she turned down a buyer who would have moved the weaving abroad: loyalty above growth. And in 2024 she chose Kaisa as her successor, told her son first and in person, and keeps her reasons private. That last one matters for the demo: it is a gap she chose, and the guide will respect it. On the right is why she did this at all, and it is the part most people recognise. When her husband Elias died in 2021, she found the 1986 loan papers in his desk, every repayment ticked off in his handwriting. She had never asked him whether he was afraid when he signed, and now there is nobody to ask. She does not want Kaisa to have to guess why her mother decided things. Aino is a synthetic donor, invented for this demo, but she was captured the way a real donor would be: four interview sittings, her letters, and the L1 instruments. She agreed that Kodama may show her guide, on one condition: show where it says no, not only where it answers. That is what the demo does.",
  theme: "plate",
  duration: 4.8,
  steps: [
    { id: "life", label: "her life", to: 1.2 },
    { id: "decisions", label: "three decisions", to: 2.8 },
    { id: "why", label: "why she agreed", to: 4.8 },
  ],
  facts: [],
  Component: Aino,
});
