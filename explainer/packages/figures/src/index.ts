import type { FigureDef } from "@explainer/kit";
import { cover } from "./cover";
import { positioning } from "./positioning";
import { actors } from "./actors";
import { rings } from "./rings";
import { memoromeFigure } from "./memorome";
import { voice } from "./voice";
import { context } from "./context";
import { cite } from "./cite";
import { hosting } from "./hosting";
import { system } from "./system";
import { built } from "./built";
import { workspace } from "./workspace";
import { evals } from "./evals";

export const SLIDES: FigureDef[] = [
  cover,
  positioning,
  actors,
  rings,
  memoromeFigure,
  voice,
  context,
  cite,
  hosting,
  system,
  built,
  workspace,
  evals,
];
