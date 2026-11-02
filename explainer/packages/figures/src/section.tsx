import type { ReactNode } from "react";
import { C, F, GRID, TYPE, defineFigure, easeCubicOut, rise, seg, type FigureDef, type FigureProps } from "@explainer/kit";

/** Slide coordinates of the final deck's section divider (its "Addendum" page), measured at 1920 x 1080. */
const DOT_Y = 266;
const TITLE_Y = 300;
const SUB_Y = 452;
const RULE_Y = 590;
const LIST_Y = 630;
const NOTE_Y = 930;

/** A section divider in the final deck's style: dot, large Cinzel title, italic line, a hairline, then a short list. */
function Divider({
  t,
  title,
  sub,
  list,
  note,
}: {
  t: number;
  title: string;
  sub: string;
  list?: [string, string][];
  note?: ReactNode;
}) {
  const head = seg(t, 0, 0.8, easeCubicOut);
  const rest = seg(t, 0.6, 1.4, easeCubicOut);
  const cols = 3;
  return (
    <div style={{ position: "absolute", inset: 0, background: C.parchment }}>
      <div style={{ position: "absolute", right: GRID.margin, top: GRID.eyebrowY, marginRight: "-0.3em", ...TYPE.wordmark }}>KODAMA</div>
      <div style={{ position: "absolute", left: GRID.margin + 2, top: DOT_Y, width: 18, height: 18, borderRadius: 9, background: C.bark, opacity: head }} />
      <div style={{ position: "absolute", left: GRID.margin, top: TITLE_Y, font: `700 88px/1.15 ${F.display}`, color: C.moss, letterSpacing: "0.01em", ...rise(head) }}>
        {title}
      </div>
      <div style={{ position: "absolute", left: GRID.margin, top: SUB_Y, ...TYPE.footer, fontSize: 30, ...rise(head) }}>{sub}</div>
      <div style={{ position: "absolute", left: GRID.margin, top: RULE_Y, width: 1664, height: 1.5, background: C.hairline, opacity: rest }} />
      {list && (
        <div
          style={{
            position: "absolute",
            left: GRID.margin,
            top: LIST_Y,
            width: 1664,
            display: "grid",
            gridTemplateColumns: `repeat(${cols}, 1fr)`,
            gridAutoFlow: "column",
            gridTemplateRows: `repeat(${Math.ceil(list.length / cols)}, auto)`,
            rowGap: 14,
            columnGap: 24,
            ...rise(rest),
          }}
        >
          {list.map(([k, v]) => (
            <div key={k} style={{ ...TYPE.body, fontSize: 24, color: C.sage }}>
              <span style={{ font: `600 24px/1.4 ${F.serif}`, color: C.bark, marginRight: 14 }}>{k}</span>
              {v}
            </div>
          ))}
        </div>
      )}
      {note && <div style={{ position: "absolute", left: GRID.margin, top: NOTE_Y, ...TYPE.body, fontSize: 24, color: C.sage, opacity: rest }}>{note}</div>}
    </div>
  );
}

export const technology = defineFigure({
  id: "technology",
  eyebrow: "Technology and the product",
  title: "Technology and the product",
  caption: "",
  bare: true,
  notes:
    "Thank you, Javier. I am Anton, and I build Kodama. For the next fifteen minutes I will show you how it works, and then I will show you the product itself, live, with real software on a synthetic donor.",
  theme: "plate",
  duration: 1.4,
  steps: [{ id: "title", label: "title", to: 1.4 }],
  facts: [],
  Component: ({ t }: FigureProps) => (
    <Divider
      t={t}
      title="Technology and the product"
      sub="How Kodama works, and the product itself, live. Anton Chernov, co-founder and CTO."
      list={[
        ["14", "Technology and the product"],
        ["15", "Meet Aino and Kaisa"],
        ["16", "The platform"],
        ["17", "From a life to a memorome"],
        ["18", "Cite or abstain"],
        ["19", "Live demo"],
        ["20", "Every promise is a test"],
        ["21", "Where we are"],
        ["22", "Questions"],
      ]}
    />
  ),
});

export const questions = defineFigure({
  id: "questions",
  eyebrow: "Questions",
  title: "Questions",
  caption: "",
  bare: true,
  notes:
    "That is Kodama: a guide that speaks about the donor, never as the donor, cites what it says, says no where it must, and is tested on every change. The software you saw is running today. Thank you. We are happy to take your questions, and you are welcome to ask Aino's guide yourselves.",
  theme: "plate",
  duration: 1.4,
  steps: [{ id: "title", label: "title", to: 1.4 }],
  facts: [],
  Component: ({ t }: FigureProps) => (
    <Divider
      t={t}
      title="Questions"
      sub="Ask us, or ask Aino's guide. The detail behind the answers is in the addendum."
      list={[
        ["A1–A15", "The business"],
        ["A16–A21", "How it works, in technical detail"],
      ]}
    />
  ),
});

/** The final deck's addendum divider, with the technical slides listed as A16 to A21. Replaces its own page. */
export const addendumDivider: FigureDef = defineFigure({
  id: "addendum-divider",
  eyebrow: "Addendum",
  title: "Addendum",
  caption: "",
  bare: true,
  notes: "The addendum: detail for the question session, not for presenting.",
  theme: "plate",
  duration: 1.4,
  steps: [{ id: "title", label: "title", to: 1.4 }],
  facts: [],
  Component: ({ t }: FigureProps) => (
    <Divider
      t={t}
      title="Addendum"
      sub="The detail behind the answers. For the question session, not for presenting."
      list={[
        ["A1", "Market sizing"],
        ["A2", "Competition"],
        ["A3", "Business model canvas"],
        ["A4", "Value propositions"],
        ["A5", "Blue Ocean"],
        ["A6", "Non-customers"],
        ["A7", "Data"],
        ["A8", "Operations"],
        ["A9", "Regulation"],
        ["A10", "Cash flow"],
        ["A11", "The 90-day plan"],
        ["A12", "Brand"],
        ["A13", "Culture"],
        ["A14", "Open risks"],
        ["A15", "Validation detail"],
      ]}
      note={
        <>
          <span style={{ font: `600 24px/1.4 ${F.serif}`, color: C.bark, marginRight: 14 }}>A16–A21</span>
          How it works, in technical detail: where it runs, the four layers, compiling, the memorome, backthoughts, the ethical framework
        </>
      }
    />
  ),
});
