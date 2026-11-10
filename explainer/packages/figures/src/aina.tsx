import { Art, Block, C, GRID, Path, Stage, TYPE, Thread, colX, defineFigure, easeCubicOut, pt, rise, seg, type FigureProps } from "@explainer/kit";
import { Icon, Sources, box } from "./schematic";
import photos from "../../../data/photos.json";

const CARD_Y = 40;
const CARD_H = 470;
const NOTE = box(0, 590, 1664, 90);

const PHOTO = 150;

/** One person: who they are, in at most three sentences, with a synthetic portrait (kodama/docs/16-demo.md §2.7). */
function Person({
  x,
  role,
  name,
  lines,
  photo,
  accent,
  show,
}: {
  x: number;
  role: string;
  name: string;
  lines: string[];
  photo: string;
  accent?: boolean;
  show: number;
}) {
  return (
    <Block x={x} y={CARD_Y} w={GRID.col} h={CARD_H}>
      <div
        data-fit=""
        style={{
          boxSizing: "border-box",
          height: "100%",
          background: accent ? C.oxblood : C.paperWarm,
          borderRadius: 6,
          padding: "34px 38px",
          ...rise(show),
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 24, marginBottom: 22 }}>
          <img
            src={photo}
            alt=""
            style={{ width: PHOTO, height: PHOTO, objectFit: "cover", objectPosition: "50% 25%", borderRadius: 4, flexShrink: 0 }}
          />
          <div>
            <div style={{ ...TYPE.kicker, fontSize: 22, color: accent ? C.oxbloodHead : C.ochre, marginBottom: 14 }}>{role}</div>
            <div style={{ ...TYPE.heading, fontSize: 40, color: accent ? C.parchment : C.moss }}>{name}</div>
          </div>
        </div>
        {lines.map((l) => (
          <div key={l} style={{ ...TYPE.body, fontSize: 27, lineHeight: 1.45, color: accent ? C.oxbloodInk : C.sage, marginBottom: 14 }}>
            {l}
          </div>
        ))}
      </div>
    </Block>
  );
}

function Aina({ t }: FigureProps) {
  const donor = seg(t, 0, 0.8, easeCubicOut);
  const guide = seg(t, 0.8, 1.6, easeCubicOut);
  const listener = seg(t, 1.6, 2.4, easeCubicOut);
  const wire = seg(t, 0.8, 2.4);
  const note = seg(t, 2.4, 3.0, easeCubicOut);
  const y = CARD_Y + CARD_H / 2;

  return (
    <Stage>
      <Art>
        <Thread path={Path.line(pt(GRID.col + 2, y), pt(colX(1) - 2, y))} u={wire} color={C.ochre} width={2.5} arrow />
        <Thread path={Path.line(pt(colX(1) + GRID.col + 2, y), pt(colX(2) - 2, y))} u={wire} color={C.ochre} width={2.5} arrow />
      </Art>
      <Person
        x={colX(0)}
        role="The donor"
        name="Aina, 73"
        photo={photos["aina-2026"]}
        lines={["Founded a weaving mill in Tampere in 1986.", "On 1 January 2027 she retires."]}
        show={donor}
      />
      <Block x={colX(1)} y={CARD_Y} w={GRID.col} h={CARD_H}>
        <div
          data-fit=""
          style={{
            boxSizing: "border-box",
            height: "100%",
            borderRadius: 6,
            border: `2px solid ${C.ochre}`,
            padding: "34px 38px",
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            justifyContent: "center",
            textAlign: "center",
            gap: 24,
            ...rise(guide),
          }}
        >
          <Icon name="wave" size={64} color={C.ochre} />
          <div style={{ ...TYPE.heading, fontSize: 40 }}>Her guide</div>
          <div style={{ ...TYPE.lead, fontSize: 30, lineHeight: 1.4 }}>Passes on how she decided, not only what happened.</div>
        </div>
      </Block>
      <Person
        x={colX(2)}
        role="The listener"
        name="Kaisa, her daughter"
        photo={photos["kaisa-2026"]}
        lines={["Takes over the mill.", "Will ask the guide as a daughter, and as the new CEO."]}
        accent
        show={listener}
      />
      <Sources b={NOTE} title="A synthetic donor" show={note}>
        Aina is invented for this demo, and captured the way a real donor would be.{" "}
        <span style={{ color: C.parchment }}>Everything you will hear comes from her archive.</span>
      </Sources>
    </Stage>
  );
}

export const aina = defineFigure({
  id: "aina",
  eyebrow: "Technology · Our example",
  title: "Meet Aina and Kaisa",
  caption: "One donor, one listener. The rest of their story you will hear from the guide.",
  notes:
    "Meet Aina. She is the donor: 73, she founded a weaving mill in Tampere in 1986, and on the first of January she retires. The listener is her daughter Kaisa, who takes over the mill and will use the guide both as a daughter and as the new CEO. Aina is synthetic, invented for this demo and captured the way a real donor would be. I will not tell you her story; you will hear it from her guide.",
  theme: "plate",
  duration: 3.0,
  steps: [
    { id: "donor", label: "the donor", to: 0.8 },
    { id: "guide", label: "her guide", to: 1.6 },
    { id: "listener", label: "the listener", to: 3.0 },
  ],
  facts: [],
  Component: Aina,
});
