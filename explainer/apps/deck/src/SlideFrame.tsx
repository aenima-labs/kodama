import { pageLabel } from "@explainer/figures";
import { C, FIG_H, FIG_W, GRID, THEMES, TYPE, stepIndexAt, type FigureDef } from "@explainer/kit";

export const SLIDE_W = 1920;
export const SLIDE_H = 1080;

/** The final deck's chrome: dot and eyebrow, wordmark, one-line title, figure, footer note and page number. */
export function SlideFrame({ fig, index, t }: { fig: FigureDef; index: number; t: number }) {
  const theme = THEMES[fig.theme];
  const step = stepIndexAt(fig.steps, t);
  const dark = fig.theme !== "plate";
  const ink = dark ? C.parchment : C.moss;
  const soft = dark ? C.goldTan : C.bark;
  const { Component } = fig;

  if (fig.bare) {
    return (
      <div className="slide" data-slide={fig.id} style={{ background: theme.bg, color: theme.ink }}>
        <div className="bare">
          <Component t={t} step={step} w={SLIDE_W} h={SLIDE_H} />
        </div>
      </div>
    );
  }

  return (
    <div className="slide" data-slide={fig.id} style={{ background: theme.bg, color: theme.ink }}>
      <div style={{ position: "absolute", left: GRID.margin, top: GRID.eyebrowY, whiteSpace: "nowrap", ...TYPE.eyebrow, color: theme.accent }}>
        <span style={{ marginRight: 16 }}>•</span>
        {fig.eyebrow}
      </div>
      <div style={{ position: "absolute", right: GRID.margin, top: GRID.eyebrowY, marginRight: "-0.3em", ...TYPE.wordmark, color: ink }}>
        KODAMA
      </div>
      <h1
        data-fit="line"
        style={{ position: "absolute", left: GRID.margin, top: GRID.titleY - 4, width: FIG_W, margin: 0, whiteSpace: "nowrap", ...TYPE.title, color: ink }}
      >
        {fig.title}
      </h1>
      <div style={{ position: "absolute", left: GRID.margin, top: GRID.contentY, width: FIG_W, height: FIG_H }}>
        <Component t={t} step={step} w={FIG_W} h={FIG_H} />
      </div>
      <p
        data-fit="line"
        style={{ position: "absolute", left: GRID.margin, top: GRID.footerY, width: FIG_W - 120, margin: 0, whiteSpace: "nowrap", ...TYPE.footer, color: soft }}
      >
        {fig.caption}
      </p>
      <div style={{ position: "absolute", right: GRID.margin, top: GRID.footerY, ...TYPE.footer, fontStyle: "normal", color: soft }}>
        {pageLabel(index)}
      </div>
    </div>
  );
}
