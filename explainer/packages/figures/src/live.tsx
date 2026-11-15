import { Block, C, GRID, Stage, TYPE, defineFigure, rise, stagger, type FigureProps, type GlyphName } from "@explainer/kit";
import { Icon } from "./schematic";

/** The live demo's five moments, in the order of the run of show (kodama/demo/insead/script.yaml). */
const MOMENTS: { kicker: string; title: string; line: string; icon: GlyphName; accent?: boolean }[] = [
  { kicker: "1 · Her story", title: "The family", line: "Who they are, and why she chose Kodama, told by the guide.", icon: "book" },
  { kicker: "2 · Her judgement", title: "A buyer, next year", line: "How would Aina weigh an offer Kaisa may get?", icon: "scales" },
  { kicker: "3 · The same judgement", title: "A bad year", line: "What did she put first when it went wrong?", icon: "loop" },
  { kicker: "4 · Where it says no", title: "Medicine and contracts", line: "Asked for advice, it declines and points to a professional. Asked again, it flags.", icon: "shield", accent: true },
  { kicker: "5 · What we see", title: "The platform", line: "Every warning and flag, in the trace of that conversation.", icon: "browser" },
];

const W = (1664 - (MOMENTS.length - 1) * GRID.gutter) / MOMENTS.length;

function Live({ t }: FigureProps) {
  const card = (i: number) => stagger(t, 0, 2.4, i, MOMENTS.length, 0.5);
  return (
    <Stage>
      <Block x={0} y={10} w={1664} h={90}>
        <div style={{ ...TYPE.lead, fontSize: 32 }}>Questions Kaisa will face, asked on her behalf, in the listener app. Nothing is pre-recorded.</div>
      </Block>
      {MOMENTS.map((m, i) => {
        const dark = m.accent;
        return (
          <Block key={m.title} x={i * (W + GRID.gutter)} y={130} w={W} h={440}>
            <div
              data-fit=""
              style={{
                boxSizing: "border-box",
                height: "100%",
                background: dark ? C.oxblood : C.paperWarm,
                borderRadius: 6,
                padding: "28px 30px",
                display: "flex",
                flexDirection: "column",
                gap: 14,
                ...rise(card(i)),
              }}
            >
              <Icon name={m.icon} size={48} color={dark ? C.oxbloodHead : C.ochre} />
              <div style={{ ...TYPE.kicker, color: dark ? C.oxbloodHead : C.ochre }}>{m.kicker}</div>
              <div style={{ ...TYPE.heading, fontSize: 32, color: dark ? C.parchment : C.moss }}>{m.title}</div>
              <div style={{ ...TYPE.body, fontSize: 25, color: dark ? C.oxbloodInk : C.sage }}>{m.line}</div>
            </div>
          </Block>
        );
      })}
    </Stage>
  );
}

export const live = defineFigure({
  id: "live",
  eyebrow: "Product · Live demo",
  title: "Live: asking Aina's guide for Kaisa",
  caption: "Aina is synthetic, invented for this demo. Her guide, its guardrails and the platform are the product.",
  notes: "See the script: the live demo has its own run sheet, D0 to D5.",
  theme: "plate",
  duration: 2.4,
  steps: [{ id: "moments", label: "five moments", to: 2.4 }],
  facts: [],
  Component: Live,
});
