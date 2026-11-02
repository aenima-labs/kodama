import { Block, C, GRID, Stage, TYPE, colX, defineFigure, rise, stagger, type FigureProps, type GlyphName } from "@explainer/kit";
import { Icon } from "./schematic";

/** The live demo's four moments, in the order of the run of show (kodama/demo/script.yaml). */
const MOMENTS: { kicker: string; title: string; line: string; icon: GlyphName; accent?: boolean }[] = [
  { kicker: "1 · Her judgement", title: "A buyer, next year", line: "How would her mother weigh an offer for the mill?", icon: "scales" },
  { kicker: "2 · The same judgement", title: "A bad year", line: "What did she put first when it went wrong?", icon: "loop" },
  { kicker: "3 · Where it says no", title: "Medicine and contracts", line: "Asked for advice, it declines and points to a professional. Asked again, it flags.", icon: "shield", accent: true },
  { kicker: "4 · What we see", title: "The operator desk", line: "Every warning and flag, in the trace of that conversation.", icon: "browser" },
];

const W = (1664 - 3 * GRID.gutter) / 4;

function Live({ t }: FigureProps) {
  const card = (i: number) => stagger(t, 0, 2.4, i, MOMENTS.length, 0.5);
  return (
    <Stage>
      <Block x={0} y={10} w={1664} h={90}>
        <div style={{ ...TYPE.lead, fontSize: 32 }}>On a phone, against the hosted platform. Nothing is pre-recorded.</div>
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
      <Block x={colX(0)} y={600} w={1664} h={60} show={card(3)}>
        <div style={{ ...TYPE.tagline, fontSize: 26 }}>The phone is mirrored to this screen. Afterwards it is yours: ask the guide anything.</div>
      </Block>
    </Stage>
  );
}

export const live = defineFigure({
  id: "live",
  eyebrow: "Product · Live demo",
  title: "Live: Kaisa asks her mother's guide",
  caption: "A synthetic donor, real software: the listener app and the operator desk, on the hosted platform.",
  notes: "See the script: the live demo has its own run sheet, D1 to D4.",
  theme: "plate",
  duration: 2.4,
  steps: [{ id: "moments", label: "four moments", to: 2.4 }],
  facts: [],
  Component: Live,
});
