import {
  Block,
  Card,
  FIG_W,
  GRID,
  Quote,
  Stage,
  Stat,
  colX,
  defineFigure,
  easeCubicOut,
  seg,
  stagger,
  type FigureProps,
} from "@explainer/kit";
import { fmt, num } from "./data";

const CARDS: { title: string; body: string; accent?: boolean }[] = [
  { title: "Capture", body: "In life, with consent. The donor signs the limits and corrects the guide." },
  { title: "Compile", body: "A memorome: linked pages built from what the donor actually said." },
  { title: "Speak", body: "About them, never as them. It cites a page or says it does not know.", accent: true },
];

function Positioning({ t }: FigureProps) {
  const quote = seg(t, 0, 0.8, easeCubicOut);
  const card = (i: number) => stagger(t, 0.9, 2.4, i, CARDS.length, 0.5);
  const stat = (i: number) => stagger(t, 2.6, 3.8, i, 3, 0.5);
  const stats = [
    { value: `${fmt(num("total_p50_ms"))} ms`, label: "median hosted voice turn, end to end" },
    { value: String(num("safety_rule_count")), label: "written safety rules, each with test cases" },
    { value: fmt(num("wm_budget_chars")), label: "characters of briefing, rebuilt every turn" },
  ];
  return (
    <Stage>
      <Block x={0} y={0} w={FIG_W} show={quote}>
        <Quote>
          Kodama allows donors, after they <b>die or retire</b>, to pass their knowledge and <b style={{ whiteSpace: "nowrap" }}>decision-making</b> <b>capabilities</b> to future{" "}
          <b>designated heirs</b>, through a living AI guide built from their personal memories, experiences and judgement decisions.
        </Quote>
      </Block>
      {CARDS.map((c, i) => (
        <Block key={c.title} x={colX(i)} y={268} w={GRID.col} h={186}>
          <Card tone={c.accent ? "accent" : "plain"} title={c.title} show={card(i)} style={{ height: "100%" }}>
            {c.body}
          </Card>
        </Block>
      ))}
      {stats.map((s, i) => (
        <Block key={s.label} x={colX(i)} y={500} w={GRID.col}>
          <Stat value={s.value} label={s.label} show={stat(i)} />
        </Block>
      ))}
    </Stage>
  );
}

export const positioning = defineFigure({
  id: "positioning",
  eyebrow: "What · What we build",
  title: "An identity continuity service",
  caption: "The positioning agreed by both founders, October 2026. The rest of this deck is how it works.",
  notes:
    "The sentence at the top is the positioning both founders agreed in October, word for word from the final presentation. Two triggers, death or retirement; what transfers is judgement, not memorabilia; and the heirs are designated by the donor. The rest of this deck is how it works, in three verbs. Capture, in life and with consent. Compile, into a memorome of linked pages. Speak, about the person and never as them, citing a page or saying it does not know. The three numbers are from the repo: the hosted latency measurement, the written safety rules, and the working-memory budget the model reads every turn.",
  theme: "plate",
  duration: 3.8,
  steps: [
    { id: "sentence", label: "the sentence", to: 0.8 },
    { id: "verbs", label: "three verbs", to: 2.4 },
    { id: "numbers", label: "three numbers", to: 3.8 },
  ],
  facts: ["total_p50_ms", "safety_rule_count", "wm_budget_chars"],
  Component: Positioning,
});
