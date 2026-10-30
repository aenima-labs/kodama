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

/** Addendum versions: the same figure under the final deck's "Addendum" eyebrow. */
const addendum = (fig: FigureDef, topic: string): FigureDef => ({ ...fig, eyebrow: `Addendum · ${topic}` });

/**
 * Drop-in slides for the final presentation: no cover, the final deck's chrome.
 * HOW sits in its "How" section, where the demo is; ADDENDUM follows the deck's own addendum.
 */
export const HOW: FigureDef[] = [aino, platform, deploy, layers, compile, memoromeFigure, cite];
export const ADDENDUM: FigureDef[] = [
  addendum(backthoughts, "Backthoughts"),
  addendum(guardian, "L0, the ethical framework"),
  addendum(evals, "How we work with evals"),
];
export const SLIDES: FigureDef[] = [...HOW, ...ADDENDUM];

/** Page number of the first How slide, where these slides land in the final deck (its demo slot). */
export const FIRST_PAGE = 14;

/** Number of the first addendum slide: the final deck's addendum runs A1 to A15. */
export const FIRST_ADDENDUM = 16;

export const pageLabel = (index: number): string =>
  index < HOW.length ? String(FIRST_PAGE + index).padStart(2, "0") : `A${FIRST_ADDENDUM + index - HOW.length}`;
