import type { FigureDef } from "@explainer/kit";
import { aino } from "./aino";
import { platform } from "./platform";
import { deploy } from "./deploy";
import { layers } from "./layers";
import { compile } from "./compile";
import { memoromeFigure } from "./memorome";
import { backthoughts } from "./backthoughts";
import { guardian } from "./guardian";
import { cite } from "./cite";
import { evals } from "./evals";
import { technology, questions, addendumDivider } from "./section";
import { lifeToMemorome } from "./lifeToMemorome";
import { live } from "./live";
import { evalsLive } from "./evalsLive";
import { progress } from "./progress";

export { addendumDivider, evals };
export { EVAL_RESULTS } from "./evalsLive";

/** Addendum versions: the same figure under the final deck's "Addendum" eyebrow. */
const addendum = (fig: FigureDef, topic: string): FigureDef => ({ ...fig, eyebrow: `Addendum · ${topic}` });

/**
 * Drop-in slides for the final presentation, with the final deck's chrome.
 * HOW is Anton's part, "Technology and the product" (pages 14 to 22, 15 minutes with the live demo);
 * ADDENDUM follows the deck's own A1 to A15. The script is kodama/demo/presenter-script.md.
 */
export const HOW: FigureDef[] = [technology, aino, platform, lifeToMemorome, cite, live, evalsLive, progress, questions];
export const ADDENDUM: FigureDef[] = [
  addendum(deploy, "Where it runs"),
  addendum(layers, "Four layers, implemented"),
  addendum(compile, "Compiling the memorome"),
  addendum(memoromeFigure, "The memorome"),
  addendum(backthoughts, "Backthoughts"),
  addendum(guardian, "L0, the ethical framework"),
];
/** HOW, then the deck's addendum divider (rebuilt to list A16 to A21), then the technical addendum. */
export const SLIDES: FigureDef[] = [...HOW, addendumDivider, ...ADDENDUM];

/** Page number of the first slide of Anton's part, where these slides land in the final deck. */
export const FIRST_PAGE = 14;

/** Number of the first addendum slide: the final deck's addendum runs A1 to A15. */
export const FIRST_ADDENDUM = 16;

export const pageLabel = (index: number): string => {
  if (index < HOW.length) return String(FIRST_PAGE + index).padStart(2, "0");
  if (index === HOW.length) return "";
  return `A${FIRST_ADDENDUM + index - HOW.length - 1}`;
};
