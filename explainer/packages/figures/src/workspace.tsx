import { Block, Card, ColumnHead, FIG_W, GRID, Stage, TYPE, defineFigure, easeCubicOut, seg, stagger, type FigureProps } from "@explainer/kit";

const HALF = (FIG_W - GRID.gutter) / 2;

const SIDES: { heading: string; tagline: string; items: { title: string; body: string; code?: string }[] }[] = [
  {
    heading: "Deterministic",
    tagline: "The same result every time.",
    items: [
      {
        title: "Tasks",
        body: "Plain Python, called by name: the methods of the workspace. One command for people and for agents.",
        code: "uv run inv test.all",
      },
      {
        title: "Continuous integration",
        body: "Every pull request runs the checks, and a failure stops the merge. Quality without a conversation.",
        code: ".github/workflows/ci.yml",
      },
    ],
  },
  {
    heading: "The model",
    tagline: "Judgement, steered by text.",
    items: [
      {
        title: "Rules",
        body: "Plain-text instructions in every prompt: how we write, what is forbidden, when to stop and ask.",
        code: ".cursor/rules/no-hacks.mdc",
      },
      {
        title: "Skills and MCP servers",
        body: "Saved instructions, or tools outside the repository. The eval runner reads a trial's memorome this way.",
      },
    ],
  },
];

const CARD_H = 252;

function Workspace({ t }: FigureProps) {
  const head = (s: number) => seg(t, s * 1.6, s * 1.6 + 0.6, easeCubicOut);
  const card = (s: number, i: number) => stagger(t, s * 1.6 + 0.3, s * 1.6 + 1.6, i, 2, 0.6);
  return (
    <Stage>
      {SIDES.map((side, s) => (
        <Block key={side.heading} x={s * (HALF + GRID.gutter)} y={0} w={HALF}>
          <ColumnHead heading={side.heading} tagline={side.tagline} show={head(s)} />
          <div style={{ display: "flex", flexDirection: "column", gap: GRID.gutter, marginTop: 24 }}>
            {side.items.map((item, i) => (
              <Card key={item.title} title={item.title} show={card(s, i)} style={{ height: CARD_H }} pad="26px 32px">
                <div>{item.body}</div>
                {item.code && <div style={{ ...TYPE.mono, marginTop: 14 }}>{item.code}</div>}
              </Card>
            ))}
          </div>
        </Block>
      ))}
    </Stage>
  );
}

export const workspace = defineFigure({
  id: "workspace",
  eyebrow: "Built with agents · The workspace",
  title: "Code for what is exact, the model for what is judged",
  caption: "Locally, a task almost always beats a skill or an MCP server: it is just code, and it can be tested.",
  notes:
    "The Kodama workspace has two kinds of tools. Deterministic ones do the same thing every time: invoke tasks, plain Python that the agent calls by name as the methods of the workspace, and continuous integration, which runs the checks on every pull request and refuses the merge if one fails. The rules say there is no Makefile and never will be. The other kind is the model, steered by text: rules included in every prompt, such as no hacks, and skills and MCP servers, which let the model follow saved instructions or call tools outside the repository; the eval runner reads a trial's memorome through one. The view: locally, a task is almost always better than a skill or an MCP server, because it is just code that lives in the repository and can be tested.",
  theme: "plate",
  duration: 3.2,
  steps: [
    { id: "exact", label: "deterministic", to: 1.6 },
    { id: "judged", label: "the model", to: 3.2 },
  ],
  facts: [],
  Component: Workspace,
});
