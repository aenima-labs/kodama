import {
  C,
  Display,
  FigureSvg,
  Label,
  Serif,
  alpha,
  defineFigure,
  easeCubicOut,
  ringPath,
  seg,
  type FigureProps,
} from "@explainer/kit";

const CX = 430;
const CY = 540;
const RINGS = 27;

function ringRadius(i: number): number {
  return 20 + i * 29 + i * i * 0.5;
}

function Cover({ t, w, h }: FigureProps) {
  const rings = [];
  for (let i = 0; i < RINGS; i++) {
    const r = ringRadius(i);
    // Rings grow outward from the heartwood, the way a tree does.
    const grow = seg(t, i * 0.085, i * 0.085 + 1.4, easeCubicOut);
    const reach = r > 360 ? Math.max(0, 1 - (r - 360) / 230) : 1;
    const bold = i % 4 === 2;
    const base = bold ? 0.85 : 0.5;
    rings.push(
      <path
        key={i}
        d={ringPath(CX, CY, r, { seed: "kodama-cover", amp: 0.075, drift: 0.55, squash: 0.97, rot: 0.3 }, i)}
        fill="none"
        stroke={bold ? "#D9CFA8" : C.goldTan}
        strokeWidth={bold ? 3.4 : 1.5}
        opacity={grow * base * reach}
        transform={`translate(${CX} ${CY}) scale(${0.25 + 0.75 * grow}) translate(${-CX} ${-CY})`}
      />,
    );
  }

  const text = seg(t, 2.0, 3.4, easeCubicOut);
  const sub = seg(t, 2.8, 4.2, easeCubicOut);
  const names = seg(t, 3.6, 5.0, easeCubicOut);
  const heart = seg(t, 0, 0.8, easeCubicOut);

  const founders = [
    { name: "Javier A. Miranda", role: "Co-founder & CEO" },
    { name: "Anton Chernov", role: "Co-founder & CTO" },
  ];

  return (
    <FigureSvg theme="moss" w={w} h={h}>
      <g>{rings}</g>
      <circle cx={CX} cy={CY} r={11 * heart} fill={C.ochre} />
      <circle cx={CX} cy={CY} r={20 * heart} fill="none" stroke="#D9CFA8" strokeWidth={3} opacity={heart} />

      <g opacity={text} transform={`translate(0 ${(1 - text) * 14})`}>
        <Label x={1010} y={150} size={24} weight={500} tone="accent">
          • How it works · Product and technology
        </Label>
        <Display x={1004} y={350} size={168} weight={600} track={0.03} tone="ink">
          Kodama
        </Display>
      </g>

      <g opacity={sub} transform={`translate(0 ${(1 - sub) * 14})`}>
        <Serif x={1010} y={440} size={40} italic color={C.goldTan} lh={1.3}>
          {"Passing a person's knowledge and\njudgement to their designated heirs."}
        </Serif>
        <Serif x={1010} y={584} size={27} tone="ink" lh={1.5}>
          {"The product, the tree, one turn,\nand how we build it with agents."}
        </Serif>
      </g>

      <line x1={1010} y1={700} x2={1792} y2={700} stroke={alpha(C.goldTan, 0.45)} strokeWidth={1.5} opacity={names} />
      <g opacity={names} transform={`translate(0 ${(1 - names) * 14})`}>
        {founders.map((f, i) => (
          <g key={f.name}>
            <Display x={1010 + i * 400} y={752} size={30} color={C.goldTan} track={0.02}>
              {f.name}
            </Display>
            <Serif x={1010 + i * 400} y={792} size={23} italic tone="ink">
              {f.role}
            </Serif>
          </g>
        ))}
      </g>

      <Label x={128} y={1004} size={22} weight={500} tone="accent" opacity={0.9}>
        Kodama, an Aenima Labs venture · Copenhagen · Lisbon
      </Label>
      <Label x={1792} y={1004} size={22} weight={500} tone="accent" opacity={0.9} anchor="end">
        Version 0.2 · October 2026
      </Label>
    </FigureSvg>
  );
}

export const cover = defineFigure({
  id: "cover",
  eyebrow: "",
  title: "Kodama: how it works",
  caption: "",
  notes:
    "Open on the rings. A tree keeps a record of every year in its wood; Kodama keeps a record of how one person decided, and passes it to the heirs they name. This deck is the product and the technology: what we capture, how it compiles, one spoken turn, and how a small team builds it with agents.",
  theme: "moss",
  bare: true,
  duration: 5.0,
  steps: [
    { id: "rings", label: "rings grow", to: 2.2 },
    { id: "title", label: "title", to: 4.2 },
    { id: "names", label: "founders", to: 5.0 },
  ],
  facts: [],
  Component: Cover,
});
