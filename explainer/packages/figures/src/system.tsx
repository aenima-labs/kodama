import {
  Block,
  Card,
  Chip,
  ColumnHead,
  FIG_W,
  GRID,
  Legend,
  MATURITY_LABEL,
  Stage,
  TYPE,
  colX,
  defineFigure,
  easeCubicOut,
  maturityTone,
  seg,
  stagger,
  type FigureProps,
} from "@explainer/kit";
import { archNode, plannedNode } from "./data";

const COLUMNS: { heading: string; tagline: string; parts: { id: string; title: string; sub: string }[] }[] = [
  {
    heading: "What people touch",
    tagline: "One Flutter codebase, and a web desk.",
    parts: [
      { id: "donor_app", title: "Donor app", sub: "iPhone, macOS and the web." },
      { id: "listener_app", title: "Listener app", sub: "iPhone and macOS." },
      { id: "desk", title: "Operator desk", sub: "Presences, invites, evals and traces." },
    ],
  },
  {
    heading: "What runs behind",
    tagline: "Services on Cloud Run.",
    parts: [
      { id: "agent", title: "Voice agent", sub: "The turn loop and its tools, over LiveKit." },
      { id: "pipeline", title: "Memorizer pipeline", sub: "Embeddings and compiled pages." },
      { id: "gears_run", title: "Eval runner", sub: "Safety and grounding suites, as a job." },
    ],
  },
  {
    heading: "Where it is kept",
    tagline: "Managed stores, one per kind of record.",
    parts: [
      { id: "postgres", title: "Catalog", sub: "Postgres: presences, operators, invites." },
      { id: "sqlite", title: "Session store", sub: "SQLite, streamed to Cloud Storage." },
      { id: "memorome_fs", title: "Memorome", sub: "Markdown pages on Cloud Storage." },
    ],
  },
];

const PLANNED = ["backthoughts", "guardrail_monitor", "consent_ledger", "archive", "local_device"];

const HEAD_H = 96;
const CARD_H = 112;
const CARD_GAP = 12;
const STRIP_Y = HEAD_H + 3 * CARD_H + 2 * CARD_GAP + 44;
const PLANNED_GAP = 16;
const PLANNED_W = (FIG_W - (PLANNED.length - 1) * PLANNED_GAP) / PLANNED.length;

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function System({ t }: FigureProps) {
  const col = (c: number) => seg(t, 0.4 * c, 0.4 * c + 0.6, easeCubicOut);
  const card = (c: number, i: number) => stagger(t, 0.4 * c + 0.2, 0.4 * c + 1.4, i, 3, 0.5);
  const strip = seg(t, 2.2, 2.8, easeCubicOut);
  const planned = (i: number) => stagger(t, 2.4, 3.6, i, PLANNED.length, 0.45);

  return (
    <Stage>
      {COLUMNS.map((c, ci) => (
        <Block key={c.heading} x={colX(ci)} y={0} w={GRID.col}>
          <ColumnHead heading={c.heading} tagline={c.tagline} h={HEAD_H} show={col(ci)} />
          <div style={{ display: "flex", flexDirection: "column", gap: CARD_GAP, marginTop: 16 }}>
            {c.parts.map((p, i) => {
              const m = archNode(p.id).maturity;
              return (
                <Card
                  key={p.id}
                  tone={maturityTone(m)}
                  title={p.title}
                  chip={m === "running" ? undefined : <Chip kind={m}>{MATURITY_LABEL[m]}</Chip>}
                  pad="18px 24px"
                  show={card(ci, i)}
                  style={{ height: CARD_H }}
                >
                  {p.sub}
                </Card>
              );
            })}
          </div>
        </Block>
      ))}
      <Block x={0} y={STRIP_Y} w={FIG_W} show={strip}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 14 }}>
          <div style={{ ...TYPE.kicker, fontSize: 21 }}>Not built yet, and drawn dashed wherever it appears</div>
          <Legend />
        </div>
      </Block>
      {PLANNED.map((id, i) => {
        const n = plannedNode(id);
        return (
          <Block key={id} x={i * (PLANNED_W + PLANNED_GAP)} y={STRIP_Y + 50} w={PLANNED_W} show={planned(i)}>
            <Card tone="planned" pad="14px 20px">
              <div style={{ ...TYPE.item, fontSize: 23, color: TYPE.body.color }}>{cap(n.label)}</div>
              <div>{cap(n.note)}</div>
            </Card>
          </Block>
        );
      })}
    </Stage>
  );
}

export const system = defineFigure({
  id: "system",
  eyebrow: "How · The system",
  title: "Solid runs today. Dashed is not built yet.",
  caption: "Maturity comes from the code and the roadmap (data/overrides/maturity.yaml), not from the drawing.",
  notes:
    "The parts, in three groups, with the honesty encoding the whole deck uses. Solid runs end to end today on the hosted stack. Gold is built but partial or unverified: the listener app has no live transcript or citation cards yet, the memorizer ingests locally but hosted ingest is not verified, and the eval runner exists as a Cloud Run job but has passed only one grounding case on hosted. Dashed is not built: the backthoughts, the guardrail monitor, the consent ledger and the fifty-year archive that the venture summary lists, and the local device. Every one of these labels comes from the architecture model in the repo.",
  theme: "plate",
  duration: 3.8,
  steps: [
    { id: "built", label: "what is built", to: 2.2 },
    { id: "planned", label: "what is not", to: 3.8 },
  ],
  facts: ["backthoughts", "consent_ledger", "archive_50y", "local_device"],
  Component: System,
});
