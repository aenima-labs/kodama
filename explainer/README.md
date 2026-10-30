# Kodama explainer: how it works

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-10-27
> **Version:** 0.2

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.2     | 2026-10-27 | Anton  | Layout and type of the final presentation deck (2026-10-26): its grid, Cinzel small caps, italic footer, flat cards with one oxblood card. Reusable layout kit (column, row, card, quote, stat, chip) and a tree slide with the tree in the middle column. Merged the Kodama slides of the KMC agents talk; thirteen slides. Backthoughts, the local device and empty working-memory slots now drawn dashed; the rings follow the final deck's L0 to L3. |
| 0.1     | 2026-10-05 | Anton  | First build: style kit, render pipeline (PDF, HTML, video, PPTX), data exporters, and eight slides (cover, visual grammar, system, tree rings, memorome, one voice turn, context composition, cite-or-abstain). |

---

## What this is

A deck that explains how Kodama works: the product and the technology, and how a small team builds it with agents. Every slide is a React component that is a pure function of time (SVG for drawings, HTML on a fixed grid for text), so the same source renders to a vector PDF, a single-file HTML presenter, MP4/GIF clips and an editable PPTX, and can later be dropped into a website article with scroll-driven steps.

The palette is the IVC53 summary (Drive: `08 - INSEAD /IVC53/style-reference`); the grid and type are the final presentation deck (`01_Kodama_Final_Presentation_Deck_2026-10-26.pdf`), measured into [packages/kit/tokens.json](packages/kit/tokens.json). The quality bar and the reference study are in [REFERENCES.md](REFERENCES.md).

## The storyline

1. Cover. 2. What we build: the agreed positioning. 3. Who it is for. 4. The four capture layers. 5. The memorome. 6. Thinking before speaking. 7. The briefing rebuilt every turn. 8. Cite or abstain. 9. Hosted and local. 10. What runs today. 11 to 13. Built with agents: what was built, the workspace, the safety evals.

Slides 3 to 6, 8 and 9 share one layout: the tree (or its rings) in the middle column, a column of rows either side.

Figures draw real structures: the Elias memorome files, the architecture model in `tasks/_architecture.py`, the hosted latency and budget numbers. Every number is a fact in [data/facts.yaml](data/facts.yaml) with its source file and whether it is verified in code, stated in docs, or only claimed.

## Quick start

```bash
uv run inv explainer.setup     # pnpm install, check Chrome and ffmpeg
uv run inv explainer.data      # export facts from the repo; fails on drift
uv run inv explainer.dev       # gallery with step buttons and a time scrubber
uv run inv explainer.build     # png, pdf, html, pptx, contact sheets (add video: --formats=...,video)
uv run inv explainer.lint      # typecheck, fact drift, text budgets, overflow
uv run inv explainer.publish   # copy finals to Drive: 02 - Concept/HowItWorks
```

Open `explainer/out/kodama-how-it-works.html` in a browser to present: arrow keys step through each figure, `n` shows notes, `f` is full screen, `g` opens the gallery.

## Outputs (`explainer/out/`, git-ignored)

- `kodama-how-it-works.pdf`: one slide per page, vector, 16:9.
- `kodama-how-it-works.html`: self-contained presenter (fonts inlined).
- `kodama-how-it-works.pptx`: native title, caption and notes; figure as picture; one slide per reveal step. Install Cinzel and IBM Plex first.
- `clips/*.mp4`, `clips/*.gif`: from `--formats=video`.
- `sheet.png`, `sheet-steps.png`: contact sheets for review.
- `slides/`: PNG of every slide and every reveal step, plus `manifest.json`.

## Layout

```
explainer/
  packages/kit/       theme and tokens, glyphs, rings and brush strokes, flows, figure contract;
                      layout.tsx: the deck grid, type scale and HTML parts (Column, Row, Card, Quote, Stat, Chip)
  packages/figures/   one file per slide; index.ts is the storyline order;
                      treeSlide.tsx and emblem.tsx: the tree-in-the-middle layout
  apps/deck/          Vite app: gallery, presenter, still and print modes
  data/               generated JSON, facts.yaml, overrides/maturity.yaml
  scripts/            render.ts (Playwright + ffmpeg), export_pptx.py, contact_sheet.py
```

## Adding a slide

The slide frame draws the chrome from the final deck: `• Section · Topic` eyebrow, wordmark, a one-line title, the italic footer note (`caption`) and a two-digit page number. A figure fills the content box, 1664 x 680 px at (128, 280), on three 539 px columns (`GRID`, `colX`, `span`).

- **Tree slide.** Most "how it works" slides are data: `defineTreeSlide({ id, eyebrow, title, caption, notes, facts, left, right })` puts the tree in the middle column and a column of rows either side, with three reveal steps. Pass `rings` for the cross-section instead of the bonsai, `rowH` to line rows up across the tree, and `links` to draw each question through the tree to its answer (see `cite.tsx`).
- **Card slide.** Compose `Stage`, `Block`, `Card`, `Quote`, `Stat`, `ColumnHead` and `Legend` from the kit (see `positioning.tsx`, `system.tsx`). One accent (oxblood) card per slide at most.
- **Drawn figure.** `defineFigure({ ... Component })` with an SVG `FigureSvg` (see `context.tsx`).

Then:

1. `Component` receives `{ t, step, w, h }`. It must be a pure function of `t`: no `Math.random`, no `Date.now`. Use `rng(seed)`, `seg(t, a, b)` and `stagger`; HTML parts take a `show` value from 0 to 1.
2. Steps: each has `to`, the time at which it has fully landed. The last step must end at `duration`; that frame is the printed still.
3. Put numbers in `data/facts.yaml`, run `uv run inv explainer.data`, and read them with `num("id")` or `str("id")`. Mark maturity on rows, cards and frames (`maturity`, `frame`, `maturityTone`): planned dashed, prototypes gold, running solid.
4. Register it in `packages/figures/src/index.ts`, then `uv run inv explainer.lint` (it fails on titles or footers that do not fit one line and on text that overflows a block) and look at `explainer.build` output.

Rubric every figure must pass: [REFERENCES.md](REFERENCES.md#quality-rubric-every-figure-must-pass-all).

## Honesty rules

- Solid means it runs today on the hosted dev stack. Gold means built but partial or unverified. Dashed means not built, and is never drawn solid.
- The IVC53 Trust layer lists an append-only consent ledger, 50-year archival and an isolated device. None exist in code; they are drawn dashed.
- Backthoughts are designed, not built: their column is dashed, only the memorizer (a prototype) carries gold, and five of the seven working-memory slots are drawn empty.
- Of the 23 written safety rules, a keyword gate enforces two live (KDL-01, KDL-04); the rest are tested in evaluations. The evals slide says so.
- Replies shown in figures are labelled illustrative. The Elias pages are real; the order they arrive in is illustrative.
- Latency numbers are from `docs/09-latency.md` (22 hosted turns), not code-verified, and are labelled as such.

## Known limits and next wave

- No app screenshots yet: the apps have no demo seed mode or golden harness. Next: capture the donor web build with Playwright against the local stack, and the iOS simulator with `xcrun simctl io`.
- Not yet drawn: presence states, onboarding graph, QR handoff, the operator desk in use, current-to-future timeline.
- Layer naming: the rings slide uses the final deck's L0 Redlines, L1 Calibration, L2 Artefacts, L3 Interview. The engineering docs still call L2 the interview and L3 the compiled memorome (`docs/12-cognition.md`); the two numberings need to be reconciled.
- The PDF embeds Cinzel as a variable font; check it in your viewer if the small caps look off.
