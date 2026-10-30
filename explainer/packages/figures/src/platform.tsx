import { Art, C, Flow, Label, Path, Stage, Thread, TYPE, defineFigure, easeCubicOut, seg, type FigureProps } from "@explainer/kit";
import { Node, box, left, right, top, bottom } from "./schematic";

const DONOR = box(0, 50, 470, 250);
const LISTENER = box(0, 390, 470, 250);
const PRESENCE = box(597, 110, 470, 470);
const DESK = box(1194, 50, 470, 250);
const STAGING = box(1194, 390, 470, 250);

const PARTS: [string, string][] = [
  ["The memorome", "their life, compiled into pages"],
  ["Backthoughts", "thinking in the background"],
  ["A voice", "listens, speaks and cites"],
];

function Platform({ t }: FigureProps) {
  const apps = seg(t, 0, 1.0, easeCubicOut);
  const presence = seg(t, 1.0, 2.0, easeCubicOut);
  const desk = seg(t, 2.2, 3.0, easeCubicOut);
  const staging = seg(t, 2.6, 3.4, easeCubicOut);
  const wires = seg(t, 1.6, 2.4);
  const ops = seg(t, 3.0, 3.8);

  const donorWire = Path.between(right(DONOR), left(PRESENCE, 0.3));
  const listenerWire = Path.between(right(LISTENER), left(PRESENCE, 0.7));
  const deskWire = Path.between(left(DESK), right(PRESENCE, 0.3));
  const release = Path.between(left(STAGING), right(PRESENCE, 0.7));
  const evals = Path.line(bottom(DESK), top(STAGING));

  return (
    <Stage>
      <Art>
        <Thread path={donorWire} u={wires} color={C.ochre} width={2.5} />
        <Thread path={listenerWire} u={wires} color={C.ochre} width={2.5} />
        {wires >= 1 && (
          <>
            <Flow path={donorWire} t={t} color={C.ochre} r={5} count={3} />
            <Flow path={donorWire.reverse()} t={t} color={C.moss} r={4} count={2} phase={0.5} />
            <Flow path={listenerWire} t={t} color={C.ochre} r={5} count={3} phase={0.3} />
            <Flow path={listenerWire.reverse()} t={t} color={C.moss} r={4} count={2} phase={0.8} />
          </>
        )}
        <Label x={533} y={160} size={18} anchor="middle" opacity={wires}>
          voice
        </Label>
        <Label x={533} y={560} size={18} anchor="middle" opacity={wires}>
          voice
        </Label>
        <Thread path={deskWire} u={ops} color={C.bark} width={2} arrow />
        <Thread path={release} u={ops} color={C.moss} width={3} arrow />
        <Thread path={evals} u={ops} color={C.bark} width={2} arrow />
        <Label x={1150} y={160} size={18} anchor="middle" opacity={ops}>
          operates
        </Label>
        <Label x={1150} y={560} size={18} anchor="middle" opacity={ops}>
          releases
        </Label>
      </Art>

      <Node b={DONOR} kicker="The donor, in life" title="Donor app" icon="mic" show={apps}>
        Guided voice interviews. Photos, letters and recordings added along the way. Corrections to the guide before it is sealed.
      </Node>
      <Node b={LISTENER} kicker="The designated heirs" title="Listener app" icon="people" show={apps}>
        A spoken conversation with the guide, about the donor. The sources it cites appear on screen.
      </Node>

      <Node b={PRESENCE} tone="accent" kicker="One for each donor" title="The presence" show={presence} pad="30px 34px">
        <div style={{ marginTop: 10 }}>
          {PARTS.map(([name, line]) => (
            <div key={name} style={{ borderTop: `1px solid rgba(234, 219, 200, 0.35)`, padding: "14px 0" }}>
              <div style={{ ...TYPE.item, fontSize: 24, color: C.parchment }}>{name}</div>
              <div>{line}</div>
            </div>
          ))}
        </div>
      </Node>

      <Node b={DESK} kicker="The Kodama team" title="Operator desk" icon="browser" show={desk}>
        Set up each presence, invite the family, read the trace of every conversation, run the evals.
      </Node>
      <Node b={STAGING} kicker="Before anything ships" title="Staging" icon="flask" show={staging}>
        A full copy of the platform. Every change meets the evals here first, and reaches families only when they pass.
      </Node>
    </Stage>
  );
}

export const platform = defineFigure({
  id: "platform",
  eyebrow: "How · The platform",
  title: "Two apps, one presence, one desk",
  caption: "Voice first: the screen only supports the conversation. Memorome, after Xiao et al., Memory is Not Search (2026).",
  notes:
    "The platform in one picture. There are two separate apps, because there are two very different people. The donor app is for capture, while the donor is alive: guided voice interviews, photos, letters and recordings added along the way, and corrections to the guide before it is sealed. The listener app is for the designated heirs, later: a spoken conversation about the donor, with the cited sources on screen. Both are voice first; the screen supports the conversation, it does not replace it. In the middle is the presence, one for each donor: the memorome, the backthoughts that think in the background, and the voice. On the right is how we run it. The operator desk is where the Kodama team sets up a presence, invites the family, reads conversation traces and runs the evals. Every change goes to a full staging copy of the platform first, and is released to families only when the evals pass. The word memorome is from Xiao and colleagues at Engramme, Memory is Not Search, 2026: the entire collection of memories from one lifetime, by analogy with the genome.",
  theme: "plate",
  duration: 3.8,
  steps: [
    { id: "apps", label: "two apps", to: 1.0 },
    { id: "presence", label: "the presence", to: 2.4 },
    { id: "desk", label: "desk and staging", to: 3.8 },
  ],
  facts: [],
  Component: Platform,
});
