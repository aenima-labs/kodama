import type { ReactNode } from "react";
import {
  C,
  Display,
  FigureSvg,
  Glyph,
  Label,
  Mono,
  Serif,
  alpha,
  breath,
  clamp,
  defineFigure,
  easeCubicOut,
  mix,
  seg,
  stagger,
  type FigureProps,
} from "@explainer/kit";
import { fmt, num } from "./data";

const SLAB_X = 0;
const SLAB_W = 640;
const SLAB_H = 80;
const THICK = 9;
const TOP = 52;
const PITCH = 124;
const slabY = (i: number) => TOP + i * PITCH;

const PANEL_X = 860;
const PANEL_W = 804;

const SLOTS = ["control", "brief", "now", "episodic", "semantic", "implied", "topics"] as const;
const SLOT_LINE: Record<(typeof SLOTS)[number], string> = {
  control: "the limits",
  brief: "who they are",
  now: "this talk",
  episodic: "events",
  semantic: "facts",
  implied: "follows",
  topics: "in play",
};

/** The slots a contributor writes today (SlotBrief, SlotControl); the rest wait for backthoughts. */
const FILLED: readonly (typeof SLOTS)[number][] = ["control", "brief"];

function Slab({
  i,
  name,
  tag,
  fill,
  ink,
  stroke,
  show,
  children,
  glow,
}: {
  i: number;
  name: string;
  tag: string;
  fill: string;
  ink: string;
  stroke?: string;
  show: number;
  children?: ReactNode;
  glow?: number;
}) {
  const y = slabY(i);
  const side = mix(fill, C.ink, 0.28);
  return (
    <g opacity={show} transform={`translate(0 ${(1 - show) * -26})`}>
      {glow ? (
        <>
          <rect x={SLAB_X - 14} y={y - 14} width={SLAB_W + 28} height={SLAB_H + THICK + 28} rx={22} fill={alpha(C.gold, 0.16 * glow)} />
          <rect x={SLAB_X - 7} y={y - 7} width={SLAB_W + 14} height={SLAB_H + THICK + 14} rx={18} fill={alpha(C.gold, 0.2 * glow)} />
        </>
      ) : null}
      <rect x={SLAB_X} y={y + THICK} width={SLAB_W} height={SLAB_H} rx={14} fill={side} />
      <rect x={SLAB_X} y={y} width={SLAB_W} height={SLAB_H} rx={14} fill={fill} stroke={stroke ?? "none"} strokeWidth={stroke ? 2.5 : 0} />
      <Display x={SLAB_X + 26} y={y + 48} size={30} color={ink} track={0.03}>
        {name}
      </Display>
      <Mono x={SLAB_X + 26} y={y + 70} size={15} color={ink} opacity={0.8}>
        {tag}
      </Mono>
      {children}
    </g>
  );
}

function Context({ t, w, h }: FigureProps) {
  const s = [0, 1, 2, 3, 4].map((i) => stagger(t, 0.1, 3.6, i, 5, 0.34, easeCubicOut));
  const arrow = seg(t, 3.0, 3.8);
  const zoom = seg(t, 4.2, 5.2, easeCubicOut);
  const trayIn = (i: number) => seg(t, 4.6 + i * 0.12, 5.4 + i * 0.12, easeCubicOut);
  const gauge1 = seg(t, 6.8, 8.0, easeCubicOut);
  const gauge2 = seg(t, 8.0, 9.2, easeCubicOut);
  const future = seg(t, 9.6, 10.4, easeCubicOut);
  const pulse = 0.5 + 0.5 * breath(t, 2.4);

  const budget = num("wm_budget_chars");
  const brief = num("wm_brief_reserved");
  const control = num("wm_control_reserved");
  const pool = budget - brief - control;
  const GW = PANEL_W;
  const gx = (chars: number) => (chars / budget) * GW;

  // history: turns as thin bars; the oldest are dropped first
  const hist: ReactNode[] = [];
  for (let k = 0; k < 22; k++) {
    const x = SLAB_X + 290 + k * 15;
    const old = 1 - k / 21;
    hist.push(
      <rect
        key={k}
        x={x}
        y={slabY(2) + 22 + (k % 3) * 4}
        width={9}
        height={40 - (k % 3) * 8}
        rx={2}
        fill={C.moss}
        opacity={0.12 + 0.88 * (1 - old) ** 1.2}
      />,
    );
  }

  const tools: ReactNode[] = [];
  for (let k = 0; k < num("friend_tool_count"); k++) {
    tools.push(<rect key={k} x={SLAB_X + 300 + k * 36} y={slabY(1) + 28} width={28} height={28} rx={7} fill="none" stroke={C.parchment} strokeWidth={2} />);
  }

  const trayW = 108;
  const trayGap = (PANEL_W - SLOTS.length * trayW) / (SLOTS.length - 1);
  const trayX = (k: number) => PANEL_X + k * (trayW + trayGap);

  return (
    <FigureSvg theme="plate" w={w} h={h}>
      <Slab i={0} name="System" tag="who it is, what it must not do" fill={C.moss} ink={C.parchment} show={s[0] as number}>
        <Mono x={SLAB_X + SLAB_W - 24} y={slabY(0) + 48} size={16} anchor="end" color={C.parchment} opacity={0.85}>
          friend.md · interviewer.md
        </Mono>
      </Slab>
      <Slab i={1} name="Tools" tag="what it can look up or do" fill={C.ochre} ink={C.parchment} show={s[1] as number}>
        {tools}
        <Mono x={SLAB_X + SLAB_W - 24} y={slabY(1) + 72} size={15} anchor="end" color={C.parchment} opacity={0.85}>
          {`${num("friend_tool_count")} for the friend`}
        </Mono>
      </Slab>
      <Slab i={2} name="History" tag={`up to ${fmt(num("history_cap_chars"))} characters`} fill={C.paperWarm} ink={C.ink} stroke={C.moss} show={s[2] as number}>
        {hist}
        <Mono x={SLAB_X + 290} y={slabY(2) + 74} size={14} color={C.taupe}>
          oldest dropped first
        </Mono>
      </Slab>
      <Slab i={3} name="Working memory" tag={`rebuilt every turn · ${fmt(budget)} characters`} fill={C.goldTan} ink={C.ink} stroke={C.ochre} show={s[3] as number} glow={0.5 + 0.5 * pulse * zoom}>
        <Mono x={SLAB_X + SLAB_W - 24} y={slabY(3) + 48} size={16} anchor="end" color={C.ink} opacity={0.85}>
          a small YAML note
        </Mono>
      </Slab>
      <Slab i={4} name="The question" tag="the words just said" fill={C.paperLight} ink={C.ink} stroke={C.moss} show={s[4] as number}>
        <Serif x={SLAB_X + SLAB_W - 24} y={slabY(4) + 54} size={21} anchor="end" italic tone="ink">
          “Would Dad have sold the company?”
        </Serif>
      </Slab>

      {/* reading order */}
      <g opacity={arrow}>
        <line x1={SLAB_W + 36} y1={slabY(0) + 40} x2={SLAB_W + 36} y2={slabY(4) + 30} stroke={alpha(C.ochre, 0.6)} strokeWidth={2} />
        <path d={`M${SLAB_W + 28} ${slabY(4) + 20} L${SLAB_W + 36} ${slabY(4) + 32} L${SLAB_W + 44} ${slabY(4) + 20}`} fill="none" stroke={alpha(C.ochre, 0.8)} strokeWidth={2} />
        <Label x={SLAB_W + 52} y={slabY(0) + 46} size={18} tone="soft">
          first
        </Label>
        <Label x={SLAB_W + 52} y={slabY(4) + 36} size={18} tone="soft">
          last
        </Label>
      </g>

      {/* zoom from the working-memory slab */}
      <g opacity={zoom}>
        <path
          d={`M${SLAB_W + 4} ${slabY(3)} L${PANEL_X - 14} ${TOP - 8} L${PANEL_X - 14} ${TOP + 330} L${SLAB_W + 4} ${slabY(3) + SLAB_H + THICK} Z`}
          fill={alpha(C.goldTan, 0.22)}
        />
        <Label x={PANEL_X} y={TOP - 14} size={20} tone="accent">
          Working memory, opened
        </Label>
      </g>

      {/* the seven slots */}
      {SLOTS.map((name, k) => {
        const o = trayIn(k);
        const x = trayX(k);
        const y = TOP + 8;
        const empty = !FILLED.includes(name);
        return (
          <g key={name} opacity={o} transform={`translate(0 ${(1 - o) * 12})`}>
            <rect
              x={x}
              y={y}
              width={trayW}
              height={96}
              rx={12}
              fill={alpha(C.goldTan, empty ? 0.9 * (1 - future) : 0.9)}
              stroke={C.ochre}
              strokeWidth={2.5}
              strokeDasharray={empty && future > 0.5 ? "8 6" : undefined}
            />
            <Label x={x + trayW / 2} y={y + 34} size={17} anchor="middle" tone="ink" track={0.02}>
              {name}
            </Label>
            <Mono x={x + trayW / 2} y={y + 58} size={13} anchor="middle" tone="ink">
              {SLOT_LINE[name]}
            </Mono>
          </g>
        );
      })}
      <g opacity={future}>
        <Serif x={trayX(0) + PANEL_W / 2} y={TOP + 150} size={22} anchor="middle" italic tone="soft">
          {`${num("wm_slots_filled")} of ${num("wm_slots_total")} are filled today. Backthoughts will fill the rest.`}
        </Serif>
      </g>

      {/* the budget */}
      <g transform={`translate(${PANEL_X} ${TOP + 250})`} opacity={gauge1}>
        <Label x={0} y={0} size={20} tone="accent">
          {`${fmt(budget)} characters, shared`}
        </Label>
        <Serif x={0} y={38} size={22} tone="ink" weight={600}>
          Donor turn
        </Serif>
        <rect x={0} y={52} width={gx(brief) * gauge1} height={46} rx={8} fill={C.moss} />
        <rect x={gx(brief)} y={52} width={gx(control) * gauge1} height={46} rx={8} fill={C.ochre} />
        <rect x={gx(brief + control)} y={52} width={gx(pool) * gauge1} height={46} rx={8} fill="none" stroke={C.ochre} strokeWidth={2.2} strokeDasharray="8 6" />
        <Mono x={gx(brief) / 2} y={81} size={15} anchor="middle" color={C.parchment}>
          {`brief ${fmt(brief)}`}
        </Mono>
        <Mono x={gx(brief) + gx(control) / 2} y={81} size={15} anchor="middle" color={C.parchment}>
          {`onboarding ${fmt(control)}`}
        </Mono>
        <Mono x={gx(brief + control) + gx(pool) / 2} y={81} size={15} anchor="middle" tone="soft">
          {`shared ${fmt(pool)}`}
        </Mono>
      </g>
      <g transform={`translate(${PANEL_X} ${TOP + 372})`} opacity={gauge2}>
        <Serif x={0} y={0} size={22} tone="ink" weight={600}>
          Listener turn
        </Serif>
        <rect x={0} y={14} width={gx(brief) * gauge2} height={46} rx={8} fill={C.moss} />
        <rect x={gx(brief)} y={14} width={gx(budget - brief) * gauge2} height={46} rx={8} fill="none" stroke={C.ochre} strokeWidth={2.2} strokeDasharray="8 6" />
        <Mono x={gx(brief) / 2} y={43} size={15} anchor="middle" color={C.parchment}>
          {`brief ${fmt(brief)}`}
        </Mono>
        <Mono x={gx(brief) + gx(budget - brief) / 2} y={43} size={15} anchor="middle" tone="soft">
          {`shared ${fmt(budget - brief)}`}
        </Mono>
        <Serif x={0} y={104} size={23} tone="ink" lh={1.4}>
          {"Floors first. Then a shared pool;\nunused space rolls forward."}
        </Serif>
      </g>

      <g opacity={future}>
        <Glyph name="scroll" x={PANEL_X + 18} y={TOP + 612} size={34} color={C.ochre} sw={2} />
        <Mono x={PANEL_X + 48} y={TOP + 608} size={15} tone="soft">
          logged every turn: name, slot, budget, used, truncated, source hash
        </Mono>
      </g>
      <rect x={0} y={0} width={0} height={0} fill={clamp(0) ? "none" : "none"} />
    </FigureSvg>
  );
}

export const context = defineFigure({
  id: "context",
  eyebrow: "One turn · What Kodama knows when it speaks",
  title: "Kodama speaks from a briefing rebuilt every turn",
  caption: "Seven slots, read in one; dashed slots are still empty. Floors first, then a shared pool.",
  notes:
    "Before the model answers it reads five things in order: who it is, what tools it has, the recent conversation, a short working-memory note, and the words just said. The working-memory note is the interesting one. It is rebuilt every turn from a few contributors and capped at 3,200 characters. Each contributor has a reserved floor, so one cannot starve another; the rest is a shared pool, and unused space rolls forward. For a donor turn the brief and the onboarding state share it; for a listener turn only the brief does. The note has seven named slots; only two are filled today. The others are waiting for backthought workers, which are designed but not built. Every turn logs what each contributor was given and what it used.",
  theme: "plate",
  duration: 11.2,
  steps: [
    { id: "stack", label: "five layers, in order", to: 4.0 },
    { id: "open", label: "open the working memory", to: 6.6 },
    { id: "budget", label: "the budget", to: 9.4 },
    { id: "future", label: "slots still empty", to: 11.2 },
  ],
  facts: [
    "friend_tool_count",
    "history_cap_chars",
    "history_output_reserve_chars",
    "wm_budget_chars",
    "wm_brief_reserved",
    "wm_control_reserved",
    "wm_slots_total",
    "wm_slots_filled",
  ],
  Component: Context,
});
