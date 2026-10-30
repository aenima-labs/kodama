# Kodama explainer: how it works

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-10-30
> **Version:** 1.2

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.2     | 2026-10-30 | Anton  | Aino Kaarnisto, the demo presence, is the example donor throughout. New first slide, Meet Aino: her life, three decisions and the loan papers, why she made the guide. The memorome, compile, layers, cite and evals slides use her memorome (`data/memorome-aino.json`); the evals examples are her judge-only gears cases. Seven How slides (14 to 20); backthoughts, the ethical framework and evals move to the final deck's addendum as A16 to A18. |
| 1.1     | 2026-10-30 | Anton  | Sources where an idea first appears, in the final deck's citation-strip style (`Sources` in schematic.tsx): memorome (Xiao et al. 2026, Memory is Not Search; Karpathy, LLM Wiki 2026), backthoughts (Kahneman 2011; Qiu et al. 2026, VoiceAgentRAG), compiling (Kumaran, Hassabis & McClelland 2016). "Backthought" is our own term. |
| 1.0     | 2026-10-30 | Anton  | Rebuilt as drop-in slides for the final presentation (v2, 2026-10-29): no cover, numbered from 14 in its How section. Nine slides: platform, where it runs, four layers implemented, compiling the memorome, the memorome, backthoughts, the ethical framework in operation, cite or abstain, evals. The deck pictures concepts, not progress: no performance figures, no model names, no maturity encoding. Removed positioning, who it is for, the system map, the context budget and the built-with-agents section. PPTX now one slide per figure by default. |
| 0.2     | 2026-10-27 | Anton  | Layout and type of the final presentation deck (2026-10-26): its grid, Cinzel small caps, italic footer, flat cards with one oxblood card. Reusable layout kit (column, row, card, quote, stat, chip) and a tree slide with the tree in the middle column. Merged the Kodama slides of the KMC agents talk; thirteen slides. Backthoughts, the local device and empty working-memory slots now drawn dashed; the rings follow the final deck's L0 to L3. |
| 0.1     | 2026-10-05 | Anton  | First build: style kit, render pipeline (PDF, HTML, video, PPTX), data exporters, and eight slides (cover, visual grammar, system, tree rings, memorome, one voice turn, context composition, cite-or-abstain). |

---

## What this is

Slides that explain how Kodama works, made to drop into the final presentation (`00 - Master Folder/01a_Kodama_Final_Presentation_v2_2026-10-29.pdf`). There is no cover or title slide: every slide carries the final deck's chrome (`• How · Topic` eyebrow, wordmark, one-line title, italic footer, page number) and is numbered from 14, where the How section meets the demo; the addendum slides are numbered from A16, after the deck's own addendum. Change `HOW`, `ADDENDUM`, `FIRST_PAGE` or `FIRST_ADDENDUM` in [packages/figures/src/index.ts](packages/figures/src/index.ts) if they land elsewhere.

Every slide is a React component that is a pure function of time (SVG for drawings, HTML on a fixed grid for text), so the same source renders to a vector PDF, a single-file HTML presenter, MP4/GIF clips and an editable PPTX.

The palette is the IVC53 summary (Drive: `08 - INSEAD /IVC53/style-reference`); the grid and type are the final presentation deck, measured into [packages/kit/tokens.json](packages/kit/tokens.json). The quality bar and the reference study are in [REFERENCES.md](REFERENCES.md).

## The storyline

The How section, pages 14 to 20, where the demo sits:

14. Meet Aino: the example donor, her three decisions, and why she made the guide. It opens the demo slot.
15. The platform: two apps (donor, listener), voice first; the presence; the operator desk and staging.
16. Where it runs: on the family's own device for data safety, or hosted for convenience.
17. Four layers, implemented: L0 guarded by the guardian, L1 to L3 compiled into the memorome, the only layer read in conversation.
18. Compiling the memorome: the raw record, the L1 profile as the lens, the memorizer, the pages.
19. The memorome: an encyclopedia of one life; kept true (conflicts, gaps, links) and found fast (catalogue, BM25, vectors, graph).
20. Cite or abstain.

The addendum, after the final deck's A1 to A15, for the question session:

- A16. Backthoughts: the briefing is rebuilt in the background, in parallel with the conversation.
- A17. L0, the ethical framework: rules with cases, graded and enforced live by the guardian.
- A18. How we work with evals: rule, cases, staging, graded, released; three real cases from the gears packs.

The final deck already shows the four layers as captured ("Four layers, captured in life"); these slides show how each is built in.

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
- `kodama-how-it-works.pptx`: one slide per figure, to drop into the final deck; native title, caption and notes, figure as picture. Install Cinzel and IBM Plex first.
- `kodama-how-it-works-steps.pptx`: the same, one slide per reveal step.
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

- **Tree slide.** `defineTreeSlide({ id, eyebrow, title, caption, notes, facts, left, right })` puts the tree in the middle column and a column of rows either side, with three reveal steps. Pass `rings` for the cross-section instead of the bonsai, `rowH` to line rows up across the tree, and `links` to draw each question through the tree to its answer (see `cite.tsx`).
- **Schematic slide.** Cards on boxes joined by drawn connectors: `Node`, `box` and the edge helpers in [schematic.tsx](packages/figures/src/schematic.tsx), `Thread` and `Flow` from the kit in an `Art` layer (see `platform.tsx`, `layers.tsx`). One accent (oxblood) card per slide at most.
- **Drawn figure.** An `Art` layer with the kit's SVG parts (see `backthoughts.tsx`, `guardian.tsx`).

Then:

1. `Component` receives `{ t, step, w, h }`. It must be a pure function of `t`: no `Math.random`, no `Date.now`. Use `rng(seed)`, `seg(t, a, b)` and `stagger`; HTML parts take a `show` value from 0 to 1.
2. Steps: each has `to`, the time at which it has fully landed. The last step must end at `duration`; that frame is the printed still.
3. If a slide shows a fact from the repo, put it in `data/facts.yaml`, run `uv run inv explainer.data`, and read it with `num("id")` or `str("id")`. Keep to the presentation rules below.
4. Register it in `packages/figures/src/index.ts`, then `uv run inv explainer.lint` (it fails on titles or footers that do not fit one line and on text that overflows a block) and look at `explainer.build` output.

Rubric every figure must pass: [REFERENCES.md](REFERENCES.md#quality-rubric-every-figure-must-pass-all).

## Presentation rules

- Concepts, not a progress report. Nothing on a slide says what is built, partial or planned; the maturity encoding in the kit (solid, gold, dashed) is not used. Dashed outlines mean an absence the product knows about (a named gap), nothing else.
- No performance figures (latency, budgets, counts of rules) and no model or vendor names. The ethical framework is "rules, each with its cases", tested before release and enforced in operation.
- Where a slide rests on someone else's idea, cite it where the idea first appears: a `Sources` strip, or the footer as the final deck does ("Sources: …"). Full references go in the speaker notes.
- Replies shown in figures are illustrative. The Elias pages and the eval cases are real (Elias is an example donor, not a person).

## Known limits and next wave

- No app screenshots yet: the apps have no demo seed mode or golden harness. Next: capture the donor web build with Playwright against the local stack, and the iOS simulator with `xcrun simctl io`.
- Layer naming: the slides use the final deck's L0 Redlines, L1 Calibration, L2 Artefacts, L3 Interview, with L3 compiled into the memorome. The engineering docs call the compiled memorome L3 (`docs/12-cognition.md`); the two numberings need to be reconciled.
- The PDF embeds Cinzel as a variable font; check it in your viewer if the small caps look off.
