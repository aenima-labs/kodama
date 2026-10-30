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

/**
 * Drop-in slides for the final presentation: no cover, the final deck's chrome.
 * They sit in its "How" section, after the go-to-market and moat slides.
 */
export const SLIDES: FigureDef[] = [aino, platform, deploy, layers, compile, memoromeFigure, backthoughts, guardian, cite, evals];

/** Page number of the first slide, where these slides land in the final deck (its demo slot). */
export const FIRST_PAGE = 14;

export const pageLabel = (index: number): string => String(FIRST_PAGE + index).padStart(2, "0");
