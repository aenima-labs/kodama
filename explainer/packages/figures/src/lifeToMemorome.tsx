import { Art, Block, C, GRID, Path, Stage, TYPE, Thread, colX, defineFigure, easeCubicOut, rise, seg, stagger, type FigureProps, type GlyphName } from "@explainer/kit";
import { Icon, box, left, right } from "./schematic";

/** Three ideas, left to right: what is kept, what is made of it, and what the guide may speak from. */
const STAGES: { kicker: string; title: string; line: string; why: string; icon: GlyphName; accent?: boolean }[] = [
  {
    kicker: "Kept as given",
    title: "The raw record",
    line: "Her self-portrait, letters, photos and recordings. Never edited.",
    why: "The evidence survives every model we will ever use.",
    icon: "scroll",
  },
  {
    kicker: "Compiled",
    title: "The memorome",
    line: "Pages for the people, events and values of one life, read through who she is. Gaps are named, not filled.",
    why: "Judgement becomes findable, not buried in hours of tape.",
    icon: "book",
  },
  {
    kicker: "Spoken from",
    title: "Only the memorome",
    line: "The guide reads pages before it speaks, and cites them.",
    why: "No answer without evidence.",
    icon: "wave",
    accent: true,
  },
];

const H = 520;
const stageBox = (i: number) => box(colX(i), 20, GRID.col, H);

function LifeToMemorome({ t }: FigureProps) {
  const card = (i: number) => stagger(t, 0, 2.4, i, STAGES.length, 0.6);
  const wire = (i: number) => seg(t, 0.6 + i * 0.8, 1.2 + i * 0.8);
  const line = seg(t, 2.4, 3.0, easeCubicOut);

  return (
    <Stage>
      <Art>
        {[0, 1].map((i) => (
          <Thread key={i} path={Path.line(right(stageBox(i)), left(stageBox(i + 1)))} u={wire(i)} color={C.ochre} width={2.5} arrow />
        ))}
      </Art>
      {STAGES.map((s, i) => {
        const b = stageBox(i);
        const dark = s.accent;
        return (
          <Block key={s.title} x={b.x} y={b.y} w={b.w} h={b.h}>
            <div
              data-fit=""
              style={{
                boxSizing: "border-box",
                height: "100%",
                background: dark ? C.oxblood : C.paperWarm,
                borderRadius: 6,
                padding: "30px 36px",
                display: "flex",
                flexDirection: "column",
                ...rise(card(i)),
              }}
            >
              <Icon name={s.icon} size={52} color={dark ? C.oxbloodHead : C.ochre} />
              <div style={{ ...TYPE.kicker, fontSize: 21, color: dark ? C.oxbloodHead : C.ochre, marginTop: 20 }}>{s.kicker}</div>
              <div style={{ ...TYPE.heading, fontSize: 36, color: dark ? C.parchment : C.moss, margin: "8px 0 16px" }}>{s.title}</div>
              <div style={{ ...TYPE.body, fontSize: 25, color: dark ? C.oxbloodInk : C.sage }}>{s.line}</div>
              <div
                style={{
                  marginTop: "auto",
                  paddingTop: 18,
                  borderTop: `1px solid ${dark ? "rgba(234, 219, 200, 0.35)" : C.hairline}`,
                  ...TYPE.tagline,
                  fontSize: 25,
                  color: dark ? C.parchment : C.moss,
                }}
              >
                {s.why}
              </div>
            </div>
          </Block>
        );
      })}
      <Block x={0} y={580} w={1664} h={80} show={line}>
        <div style={{ ...TYPE.lead, fontSize: 30, textAlign: "center" }}>
          The problem: a language model fills silence with plausible fiction. Here, it can only speak from her pages.
        </div>
      </Block>
    </Stage>
  );
}

export const lifeToMemorome = defineFigure({
  id: "life-to-memorome",
  eyebrow: "Technology · From a life to a memorome",
  title: "Raw stays untouched. Meaning is compiled.",
  caption: "Memorome, after Xiao et al., Memory is Not Search (2026): all the memories of one lifetime.",
  notes:
    "Javier showed you the four layers we capture. This is what we do with them, in three ideas. On the left, the raw record: her self-portrait, letters, photos, recordings, kept exactly as given and never edited, so the evidence outlives any model we use. In the middle, we compile it into what we call a memorome: pages for the people, events and values of one life, written through the lens of who she is, with the gaps she left named rather than filled. On the right, the rule that matters most: the guide speaks only from those pages. Why? Because a language model left alone fills silence with plausible fiction, and for a family that is the one thing we cannot allow. The details, how compiling works and how pages are found, are in the addendum.",
  theme: "plate",
  duration: 3.0,
  steps: [
    { id: "raw", label: "kept as given", to: 0.8 },
    { id: "compiled", label: "compiled", to: 1.6 },
    { id: "spoken", label: "spoken from", to: 3.0 },
  ],
  facts: [],
  Component: LifeToMemorome,
});
