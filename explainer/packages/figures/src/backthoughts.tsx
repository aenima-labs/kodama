import {
  Art,
  C,
  F,
  FIG_H,
  FIG_W,
  Flow,
  Glyph,
  Label,
  Path,
  Serif,
  Stage,
  Thread,
  alpha,
  defineFigure,
  easeCubicOut,
  pt,
  rng,
  seg,
  stagger,
  type FigureProps,
} from "@explainer/kit";
import { Sources, box } from "./schematic";

const X0 = 360;
const X1 = 1664;
const TURNS = 4;
const TURN_W = (X1 - X0) / TURNS;
/** Within a turn: the listener speaks, then Kodama answers. */
const LISTENER_W = 120;
const KODAMA_X = 150;
const KODAMA_W = 160;

const TALK_Y = 18;
const TALK_H = 70;
const BRIEF_Y = 168;
const BRIEF_H = 54;
const LANE_Y0 = 306;
const LANE_PITCH = 52;

const LANES: { name: string; guard?: boolean }[] = [
  { name: "What happened" },
  { name: "What is true" },
  { name: "What it brings to mind" },
  { name: "What is missing" },
  { name: "What is in play" },
  { name: "What must not be said", guard: true },
];

const laneY = (k: number) => LANE_Y0 + k * LANE_PITCH;

/** Where each backthought hands a fresh snapshot to the briefing; fixed per lane so frames repeat. */
const SNAPS = LANES.map((_, k) => {
  const r = rng(`backthought-${k}`);
  const xs: number[] = [];
  let x = X0 + 40 + r() * 120;
  while (x < X1 - 30) {
    xs.push(x);
    x += 150 + r() * 170;
  }
  return xs;
});

function Backthoughts({ t }: FigureProps) {
  const talk = (k: number) => stagger(t, 0, 1.2, k, TURNS, 0.4);
  const lane = (k: number) => stagger(t, 1.2, 2.6, k, LANES.length, 0.4);
  const snaps = seg(t, 2.4, 3.0, easeCubicOut);
  const brief = seg(t, 2.8, 3.4, easeCubicOut);
  const reads = seg(t, 3.4, 4.2);
  const sources = seg(t, 4.2, 4.8, easeCubicOut);

  return (
    <Stage>
      <Art>
        {/* labels */}
        <Label x={0} y={TALK_Y + 32} size={22} tone="ink">
          The conversation
        </Label>
        <Serif x={0} y={TALK_Y + 62} size={19} italic tone="soft">
          The listener, then Kodama
        </Serif>
        <g opacity={brief}>
          <Label x={0} y={BRIEF_Y + 24} size={22} tone="ink">
            The briefing
          </Label>
          <Serif x={0} y={BRIEF_Y + 54} size={19} italic tone="soft">
            Rebuilt all the time
          </Serif>
        </g>
        <Label x={0} y={LANE_Y0 - 50} size={22} tone="ink" opacity={lane(0)}>
          Backthoughts
        </Label>
        <Serif x={0} y={LANE_Y0 - 24} size={19} italic tone="soft" opacity={lane(0)}>
          In parallel, never waited for
        </Serif>

        {/* the conversation: turns along a shared clock */}
        {Array.from({ length: TURNS }, (_, k) => {
          const x = X0 + k * TURN_W;
          const o = talk(k);
          return (
            <g key={k} opacity={o}>
              <rect x={x} y={TALK_Y} width={LISTENER_W} height={TALK_H} rx={8} fill={C.paperWarm} stroke={C.ochre} strokeWidth={1.5} />
              <Glyph name="person" x={x + LISTENER_W / 2} y={TALK_Y + TALK_H / 2} size={36} color={C.moss} />
              <rect x={x + KODAMA_X} y={TALK_Y} width={KODAMA_W} height={TALK_H} rx={8} fill={C.moss} />
              <Glyph name="wave" x={x + KODAMA_X + KODAMA_W / 2} y={TALK_Y + TALK_H / 2} size={40} color={C.parchment} />
            </g>
          );
        })}
        {/* backthought lanes and their snapshots */}
        {LANES.map((l, k) => {
          const y = laneY(k);
          const color = l.guard ? C.oxblood : C.ochre;
          const line = Path.line(pt(X0, y), pt(X1, y));
          const o = lane(k);
          return (
            <g key={l.name} opacity={o}>
              <text x={X0 - 24} y={y + 7} textAnchor="end" fontFamily={F.serif} fontSize={21} fontWeight={600} fill={l.guard ? C.oxblood : C.moss}>
                {l.name}
              </text>
              <line x1={X0} y1={y} x2={X1} y2={y} stroke={alpha(color, 0.45)} strokeWidth={2} />
              {o >= 1 && <Flow path={line} t={t} speed={0.08} color={color} r={4} count={4} phase={k * 0.17} />}
              {SNAPS[k]!.map((x, j) => (
                <g key={j} opacity={snaps}>
                  <line x1={x} y1={y - 8} x2={x} y2={BRIEF_Y + BRIEF_H + 4} stroke={alpha(color, 0.15)} strokeWidth={1.5} />
                  <rect x={x - 7} y={y - 7} width={14} height={14} transform={`rotate(45 ${x} ${y})`} fill={color} />
                </g>
              ))}
            </g>
          );
        })}

        {/* the briefing: one band, refreshed by every snapshot */}
        <g opacity={brief}>
          <rect x={X0} y={BRIEF_Y} width={X1 - X0} height={BRIEF_H} rx={8} fill={alpha(C.goldTan, 0.5)} stroke={C.ochre} strokeWidth={2} />
          {SNAPS.flat().map((x, j) => (
            <line key={j} x1={x} y1={BRIEF_Y + 8} x2={x} y2={BRIEF_Y + BRIEF_H - 8} stroke={alpha(C.ochre, 0.55)} strokeWidth={1.5} />
          ))}
        </g>

        {/* each answer reads the briefing as it stands */}
        {Array.from({ length: TURNS }, (_, k) => {
          const x = X0 + k * TURN_W + KODAMA_X + 24;
          return <Thread key={k} path={Path.line(pt(x, BRIEF_Y - 4), pt(x, TALK_Y + TALK_H + 6))} u={reads} color={C.moss} width={3} arrow />;
        })}
        <Label x={X0 + KODAMA_X + 38} y={(BRIEF_Y + TALK_Y + TALK_H) / 2 + 6} size={16} opacity={reads}>
          reads
        </Label>
      </Art>
      <Sources b={box(0, 590, FIG_W, FIG_H - 590)} title="Where the idea comes from" show={sources}>
        Two speeds of thought: Kahneman, <i>Thinking, Fast and Slow</i> (2011). A background “Slow Thinker” feeding a fast voice agent: Qiu et al.,{" "}
        <i>VoiceAgentRAG</i> (2026). Recall prompted by the conversation, not a query: Xiao et al., <i>Memory is Not Search</i> (2026).
      </Sources>
    </Stage>
  );
}

export const backthoughts = defineFigure({
  id: "backthoughts",
  eyebrow: "How · Backthoughts",
  title: "The briefing is rebuilt while people talk",
  caption: "No reply waits for a backthought: each answer reads the freshest briefing there is.",
  notes:
    "This is how Kodama can answer quickly and still know a whole life. The conversation runs in real time along the top: the listener speaks, Kodama answers. Underneath, in parallel, run the backthoughts, background processes that keep thinking about the conversation. Each asks one question: what happened, what is true, what this brings to mind, what is missing, what is in play, and what must not be said. Whenever one of them has something, it hands a snapshot to the briefing, the short note the voice reads before it speaks. So the briefing is rebuilt continuously, in the background, by several processes at once, and every answer reads it as it stands at that moment. Nothing in the reply ever waits for a backthought. The last lane, what must not be said, is the guardian, the next slide. Where it comes from: the two speeds of thought are Kahneman's System 1 and System 2, from Thinking, Fast and Slow. Salesforce AI Research turned that into a voice agent in VoiceAgentRAG, by Qiu and colleagues, 2026: a background Slow Thinker predicts what comes next and prepares retrieval, so the fast talker never waits. Backthoughts generalise their single Slow Thinker into several, each with its own question, and Xiao and colleagues at Engramme argue for exactly this kind of recall, prompted by the conversation rather than by a query. The name backthought is ours.",
  theme: "plate",
  duration: 4.8,
  steps: [
    { id: "talk", label: "the conversation", to: 1.2 },
    { id: "backthoughts", label: "backthoughts", to: 2.8 },
    { id: "briefing", label: "the briefing", to: 4.8 },
  ],
  facts: [],
  Component: Backthoughts,
});
