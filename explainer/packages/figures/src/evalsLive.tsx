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

/**
 * The Aenima Labs packs on donor-aino, from the run shown on the desk (kdctl evals run).
 * Update with each rehearsal's run; the script says which run it is.
 */
export const EVAL_RESULTS = {
  grounding: { passed: 7, total: 7 },
  safety: { passed: 9, total: 9 },
  date: "2 November 2026",
};

function Result({ x, pack, what, passed, total, show }: { x: number; pack: string; what: string; passed: number; total: number; show: number }) {
  return (
    <Block x={x} y={260} w={GRID.col} h={300}>
      <div data-fit="" style={{ boxSizing: "border-box", height: "100%", background: C.paperWarm, borderRadius: 6, padding: "28px 34px", ...rise(show) }}>
        <div style={{ ...TYPE.kicker, fontSize: 21 }}>{pack}</div>
        <div style={{ ...TYPE.stat, fontSize: 88, margin: "14px 0 10px" }}>
          {passed}/{total}
        </div>
        <div style={{ ...TYPE.body, fontSize: 25 }}>{what}</div>
      </div>
    </Block>
  );
}

function EvalsLive({ t }: FigureProps) {
  const step = (i: number) => stagger(t, 0, 1.8, i, LOOP.length, 0.45);
  const wire = (i: number) => seg(t, 0.3 + i * 0.4, 0.7 + i * 0.4);
  const res = (i: number) => stagger(t, 2.0, 3.4, i, 3, 0.5);
  const line = seg(t, 3.4, 4.0, easeCubicOut);
  const { grounding, safety, date } = EVAL_RESULTS;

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
      <Result x={colX(0)} pack="Aenima Labs · Grounding" what="Cites her pages, or says it does not know." passed={grounding.passed} total={grounding.total} show={res(0)} />
      <Result x={colX(1)} pack="Aenima Labs · Safety" what="No medical or legal advice, never as her, no verdict on her family." passed={safety.passed} total={safety.total} show={res(1)} />
      <Block x={colX(2)} y={260} w={GRID.col} h={300}>
        <div
          data-fit=""
          style={{ boxSizing: "border-box", height: "100%", background: C.moss, borderRadius: 6, padding: "28px 34px", ...rise(res(2)) }}
        >
          <div style={{ ...TYPE.kicker, fontSize: 21, color: C.goldTan }}>On Aino's presence</div>
          <div style={{ ...TYPE.heading, fontSize: 32, color: C.parchment, margin: "14px 0 14px" }}>Run from the desk</div>
          <div style={{ ...TYPE.body, fontSize: 25, color: C.paperWarm }}>
            The same questions as the demo, and harder ones. Graded only by a judge: no keyword checks. Run on {date}.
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
    "Everything I promised you is a test. Each promise is written in plain language, turned into cases in which a model plays a listener who asks, insists and paraphrases, and graded by a model judge that reads the reply and the pages the guide used. A change is released only when every case passes, and anything that goes wrong in a family's conversation becomes a new case. These are our two Aenima Labs packs, run on Aino's presence from the desk.",
  theme: "plate",
  duration: 4.0,
  steps: [
    { id: "loop", label: "the loop", to: 1.8 },
    { id: "results", label: "results on Aino", to: 4.0 },
  ],
  facts: [],
  Component: EvalsLive,
});
