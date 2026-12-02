import { Block, CARD_TONES, GRID, Stage, TYPE, colX, defineFigure, easeCubicOut, rise, seg, stagger, type CardTone, type FigureProps } from "@explainer/kit";

/** Status as of the final demo (Nov 2026), from the then scope doc and the tech and product roadmap (v3). */
const COLUMNS: { heading: string; tagline: string; tone: CardTone; items: [string, string][] }[] = [
  {
    heading: "Running today",
    tagline: "What you just saw, in the EU cloud.",
    tone: "plain",
    items: [
      ["Two apps, one platform", "Voice first, hosted in the EU."],
      ["Cite or abstain", "Enforced at a gate; gaps named."],
      ["Guardrails", "Warn, then flag on the platform."],
      ["Named listeners", "A passkey each, and their own memory."],
      ["Evals", "Judge-graded packs, run from the platform."],
    ],
  },
  {
    heading: "Next · 2027",
    tagline: "After the gate: pre-orders, partners, a legal opinion.",
    tone: "prototype",
    items: [
      ["Pilot captures", "Three to five donors from the pre-order cohort."],
      ["A human in the loop", "A flag reaches a person, with a crisis protocol."],
      ["Production apps", "AI disclosure on screen, the NFC unlock, store releases."],
    ],
  },
  {
    heading: "Later",
    tagline: "When the pilots say it is worth it.",
    tone: "planned",
    items: [
      ["On the family's own device", "The same presence, offline."],
      ["Deeper memory", "Associations, richer media, more languages."],
      ["Open evals", "The evaluation framework and its packs, public."],
    ],
  },
];

function Progress({ t }: FigureProps) {
  const head = (i: number) => seg(t, i * 0.9, i * 0.9 + 0.6, easeCubicOut);
  return (
    <Stage>
      {COLUMNS.map((col, ci) => {
        const tone = CARD_TONES[col.tone];
        const rowH = col.items.length > 3 ? 100 : 140;
        return (
          <Block key={col.heading} x={colX(ci)} y={0} w={GRID.col} h={680}>
            <div style={rise(head(ci))}>
              <div style={{ ...TYPE.heading, fontSize: 32 }}>{col.heading}</div>
              <div style={{ ...TYPE.tagline, marginTop: 6, marginBottom: 20 }}>{col.tagline}</div>
            </div>
            {col.items.map(([title, line], i) => (
              <div
                key={title}
                data-fit=""
                style={{
                  boxSizing: "border-box",
                  height: rowH,
                  marginBottom: 12,
                  background: tone.bg,
                  border: tone.border,
                  borderRadius: 6,
                  padding: "14px 22px",
                  ...rise(stagger(t, ci * 0.9 + 0.3, ci * 0.9 + 1.5, i, col.items.length, 0.4)),
                }}
              >
                <div style={{ ...TYPE.item, fontSize: 24, color: tone.head }}>{title}</div>
                <div style={{ ...TYPE.body, fontSize: 21, color: tone.body }}>{line}</div>
              </div>
            ))}
          </Block>
        );
      })}
    </Stage>
  );
}

export const progress = defineFigure({
  id: "progress",
  eyebrow: "Product · Where we are",
  title: "What runs today, and what comes next",
  caption: "Built since April 2026. The 2027 plan starts only after the validation gate.",
  notes:
    "Where we are. On the left, what runs today, and what you just saw: the two apps and the platform in the EU cloud, cite or abstain enforced at a gate, guardrails that warn and then flag, named listeners who sign in with a passkey and are remembered on their own, and our evals, run from the platform. In the middle, what comes next, and only after the validation gate Javier described: three to five pilot captures from the pre-order cohort, a human in the loop when the guide flags something, and production apps with the AI disclosure and the NFC unlock. On the right, later: the same presence on the family's own device, deeper memory, and opening our evaluation framework. We are confident we can deliver this, because most of it already runs.",
  theme: "plate",
  duration: 3.2,
  steps: [
    { id: "today", label: "today", to: 1.5 },
    { id: "next", label: "next", to: 2.4 },
    { id: "later", label: "later", to: 3.2 },
  ],
  facts: [],
  Component: Progress,
});
