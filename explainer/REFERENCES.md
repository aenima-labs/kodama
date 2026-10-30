# Visual references and quality bar

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-10-27
> **Version:** 1.1

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.1     | 2026-10-27 | Anton  | The final presentation deck (2026-10-26) sets the grid and type; rubric allows its flat cards and adds the one-line title rule. |
| 1.0     | 2026-10-05 | Anton  | First reference study for the "How it works" explainer: what we take from each source, the quality rubric every figure must pass, and the motion rules. |

---

## The bar

Kodama has to be explained to people who will never read the code: wealth advisers, notaries, investors. The target is the clarity of the best popular-science explainers, in the Kodama monograph style set by the IVC53 summary. If a figure only decorates the text, it fails; the figure is the explanation.

## References and what we take

### Interactive and explorable

- [Bartosz Ciechanowski](https://ciechanow.ski/): every diagram is a live simulation you operate. Take: one concept per figure, built from simple to complex; the reader learns by moving a thing. Our version: step through a figure and scrub time.
- [Transformer Explainer](https://poloclub.github.io/transformer-explainer/) (Georgia Tech and IBM, CHI 2026; Svelte + D3, live GPT-2): one overview that expands in place through levels of abstraction. Take: system map and context stack open from the overview to the detail without changing page.
- Brendan Bycroft's LLM Visualization (bbycroft.net/llm): a real model's forward pass as a walkable 3D journey, with a pause-at-any-step mode. Take: the voice turn as a journey with real numbers on every station.
- [Anthropic circuit tracing](https://transformer-circuits.pub/2025/attribution-graphs/methods.html): attribution graphs where you trace a path, select a subgraph and group nodes into supernodes. Take: the cite-or-abstain thread highlighting, and grouping the 35 onboarding nodes into three sittings.
- [Nicky Case](https://ncase.me/trust/) (Evolution of Trust, Attractor Landscapes), [Red Blob Games](https://www.redblobgames.com/), [Complexity Explorables](https://www.complexity-explorables.org/), Bret Victor's Explorable Explanations: prose and interaction supporting each other, minimal text, warm characters. Take: donor and listener as small drawn characters, one sentence per beat.
- [Distill](https://distill.pub/) (hiatus since 2021): the standard for typeset, figure-led technical writing. Take: figure and caption as a unit; every figure reproducible from code.

### Procedural illustration and the printed plate

- [Eleanor Lutz](https://github.com/eleanorlutz/asteroids_atlas_of_space/) (Tabletop Whale): scientific illustration generated from real data in Python, split into layers, then hand-finished. Take: our figures are generated SVG groups plus a small number of art-directed overrides; the generated part never gets hand-edited.
- Haeckel and botanical plates; Edward Tufte; Isotype: the monograph look the brand design system asks for. Take: numbered callouts, leader lines, "FIG. n" captions, small multiples for change over time.

### Machine-as-metaphor cutaways

- [Fritz Kahn, Man as Industrial Palace](https://wellcomecollection.org/works/qvp2sh4y) (1926), David Macaulay's The Way Things Work, Randall Munroe's Thing Explainer: an unfamiliar system drawn as a machine you can follow with your eye, with a consistent glyph vocabulary and labels on the parts. Take: the voice turn as a workshop line; fixed glyphs for gate, store, page, thread.

### Motion

- 3Blue1Brown and Kurzgesagt: restraint, one change of colour per idea, deliberate easing, pacing that leaves silence. Take: at most one thing moves at a time unless motion is the point; ease out for arrivals, sine for breathing.

## What we do not copy

- Sandbox interactivity with no guidance. Every interactive figure has a narrative path (steps) and a reduced still.
- Neon, glass, glow-for-glow's-sake (brand rule). Stardust is allowed only where the product itself uses it.
- Anything that needs the reader's trust in a number we cannot source. Numbers come from `data/facts.yaml` with provenance.

## Quality rubric (every figure must pass all)

1. One claim. The figure title is a sentence stating it, on one line.
2. Text budget: labels of 12 words or fewer, caption of 25 words or fewer, no paragraphs inside a figure.
3. Direct labels on the objects; a legend only for the maturity encoding.
4. At most four semantic hues from the palette, plus the maturity encoding (solid, gold fill, dashed) and oxblood for negation.
5. At most five reveal steps; the last step is the printable still.
6. Legible at half size (print) and in motion; checked on the contact sheet.
7. Every number is bound to data (`facts.yaml` or an exporter); none typed into a figure.
8. Brand tone: monograph, not dashboard. Flat cards on the three-column grid as in the final deck, at most one oxblood card; no pills, shadows or gradients as decoration.
9. Honest: planned parts are dashed, prototype parts are gold-filled, and nothing is drawn solid that does not run today.
10. Deterministic: the same (step, t) always yields the same pixels.

## Motion rules

- Tokens come from the product (`KMotion`): breath 4200 ms (sine), draw 1600 ms (ease-out cubic), settle 600 ms (in-out cubic), think rotation 3200 ms.
- A step transition lasts 600 to 900 ms; a flow along an edge travels at constant speed; a particle never changes direction without a reason shown.
- Reduced motion: every figure renders its last step as a still.

## Process

Generate from data, render, look at the contact sheet and each PNG against this rubric, fix, repeat. The generated layer is never hand-edited; art direction lives in override files next to each figure.
