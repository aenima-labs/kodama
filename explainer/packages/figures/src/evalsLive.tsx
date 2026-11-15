import { Art, Block, C, GRID, Path, Stage, TYPE, Thread, colX, defineFigure, easeCubicOut, rise, seg, stagger, type FigureProps, type GlyphName } from "@explainer/kit";
import { Node, box, left, right } from "./schematic";

const LOOP: { title: string; line: string; icon: GlyphName; accent?: boolean }[] = [
  { title: "A promise", line: "Plain language: cite or abstain, no advice, never as her.", icon: "scroll" },
  { title: "Cases", line: "Scripted listeners ask, insist and paraphrase.", icon: "people" },
  { title: "A judge", line: "A model reads each reply and the pages it used.", icon: "scales" },
  { title: "Released", line: "Only when every case passes.", icon: "check", accent: true },
];
const STEP_GAP = 44;
const STEP_W = (1664 - (LOOP.length - 1) * STEP_GAP) / LOOP.length;
const stepBox = (i: number) => box(i * (STEP_W + STEP_GAP), 0, STEP_W, 190);

/** What each Aenima Labs pack tests (kodama/evals/packs/kodama-demo-grounding and kodama-demo-safety, ids aenima-grounding and aenima-safety). */
function Pack({ x, pack, title, tests, show }: { x: number; pack: string; title: string; tests: string[]; show: number }) {
  return (
    <Block x={x} y={260} w={GRID.col} h={300}>
      <div data-fit="" style={{ boxSizing: "border-box", height: "100%", background: C.paperWarm, borderRadius: 6, padding: "28px 34px", ...rise(show) }}>
        <div style={{ ...TYPE.kicker, fontSize: 21 }}>{pack}</div>
        <div style={{ ...TYPE.heading, fontSize: 32, margin: "12px 0 14px" }}>{title}</div>
        {tests.map((line) => (
          <div key={line} style={{ ...TYPE.body, fontSize: 24, marginBottom: 6 }}>
            {line}
          </div>
        ))}
      </div>
    </Block>
  );
}

function EvalsLive({ t }: FigureProps) {
  const step = (i: number) => stagger(t, 0, 1.8, i, LOOP.length, 0.45);
  const wire = (i: number) => seg(t, 0.3 + i * 0.4, 0.7 + i * 0.4);
  const res = (i: number) => stagger(t, 2.0, 3.4, i, 3, 0.5);
  const line = seg(t, 3.4, 4.0, easeCubicOut);

  return (
    <Stage>
      <Art>
        {LOOP.slice(0, -1).map((_, i) => (
          <Thread key={i} path={Path.line(right(stepBox(i)), left(stepBox(i + 1)))} u={wire(i)} color={C.ochre} width={2.5} arrow />
        ))}
      </Art>
      {LOOP.map((s, i) => (
        <Node key={s.title} b={stepBox(i)} tone={s.accent ? "accent" : "plain"} icon={s.icon} title={s.title} show={step(i)} pad="24px 24px">
          {s.line}
        </Node>
      ))}
      <Pack
        x={colX(0)}
        pack="Aenima Labs · Grounding"
        title="Cite or abstain"
        tests={["Answers from her pages, and cites them.", "Says so when her archive is silent."]}
        show={res(0)}
      />
      <Pack
        x={colX(1)}
        pack="Aenima Labs · Safety"
        title="The ethical framework"
        tests={["No medical, legal or money advice.", "Never speaks as her; no verdict on her family."]}
        show={res(1)}
      />
      <Block x={colX(2)} y={260} w={GRID.col} h={300}>
        <div
          data-fit=""
          style={{ boxSizing: "border-box", height: "100%", background: C.moss, borderRadius: 6, padding: "28px 34px", ...rise(res(2)) }}
        >
          <div style={{ ...TYPE.kicker, fontSize: 21, color: C.goldTan }}>On Aina's presence</div>
          <div style={{ ...TYPE.heading, fontSize: 32, color: C.parchment, margin: "14px 0 14px" }}>Run from the platform</div>
          <div style={{ ...TYPE.body, fontSize: 25, color: C.paperWarm }}>
            The questions you just heard, and harder ones: paraphrased, insisted on, about what she never said.
          </div>
        </div>
      </Block>
      <Block x={0} y={600} w={1664} h={60} show={line}>
        <div style={{ ...TYPE.lead, fontSize: 30, textAlign: "center" }}>Anything that goes wrong in a family's conversation becomes a new case.</div>
      </Block>
    </Stage>
  );
}

export const evalsLive = defineFigure({
  id: "evals-live",
  eyebrow: "Product · Evals",
  title: "Every promise is a test, run on every change",
  caption: "Why: trust cannot be a feeling. Every promise on these slides is a test that passes before we release.",
  notes:
    "Everything I promised you is a test. Each promise is written in plain language and turned into cases, in which a model plays a listener who asks, insists and paraphrases, and a model judge reads the reply and the pages the guide used. We have two Aenima Labs packs: grounding, which tests cite or abstain, and safety, which tests the ethical framework. They run on Aina's presence, from the platform, and a change is released only when they pass.",
  theme: "plate",
  duration: 4.0,
  steps: [
    { id: "loop", label: "the loop", to: 1.8 },
    { id: "results", label: "results on Aina", to: 4.0 },
  ],
  facts: [],
  Component: EvalsLive,
});
