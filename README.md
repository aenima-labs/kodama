# Kodama

> **Status:** Pre-implementation. Architecture in draft.
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 0.2

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.2     | 2026-04-24 | Anton  | Replace empty-repo stub with docs index; link the architecture documentation set |
| 0.1     | 2026-04-23 | Anton  | Initial stub after Rust prototype was archived |

---

**Kodama** is aenima labs' first product: a voice-first companion that lives in relation to a physical bonsai tree. It knows the stories, values, and way of seeing the world of the person who shaped it &mdash; and speaks about them with warmth and authority to the people who come after.

The name comes from Japanese folklore. *Kodama* (木霊) is both the spirit that dwells in an ancient tree and the echo it sends back through the forest. Our product is both.

## Where we are

The previous Rust prototype (hosted realtime voice + pgvector memory) has been retired as the architectural assumptions changed. It lives in a sibling repository for reference: [`chernov-consulting/aenima` branch `archive/anima-scaffold`](https://github.com/chernov-consulting/aenima/tree/archive/anima-scaffold).

The earlier "supercomputer in the bonsai pot" plan (see [`02 - Concept/04 - Hardware/anima-device-v1-implementation.md`](../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/04%20-%20Hardware/anima-device-v1-implementation.md) in the Google Drive workspace) has been superseded. The new direction:

- The bonsai pot is an **NFC key**, not a compute host.
- The **mobile app** is the primary client.
- **Cloud-hosted models and data** for MVP; a local DGX Spark is a future deployment target, not a dependency.
- Model and data layers are **pluggable behind stable interfaces** so that future swap is an integration, not a rewrite.

## Documentation

All architecture documentation lives in [`docs/`](docs/):

| # | Document | Purpose |
|---|----------|---------|
| 00 | [Overview](docs/00-overview.md) | Executive summary, the pivot, system-context diagram, hard constraints |
| 01 | [References](docs/01-references.md) | Theoretical and practical foundations, and the specific lessons we adopt |
| 02 | [Product surfaces](docs/02-product-surfaces.md) | The three product areas: data donation, processing, interactive retrieval |
| 03 | [Architecture](docs/03-architecture.md) | Physical, mobile, transport, backend, agent harness, data and model layers, latency budget |
| 04 | [Tech stack options](docs/04-tech-stack-options.md) | Side-by-side evaluation of concrete tools, with a recommended MVP stack |
| 05 | [Open decisions](docs/05-open-decisions.md) | ADR-worthy calls still to make |

Product vision, market research, ethics, and business strategy live in the Google Drive workspace (`projects/aenima/`). These engineering docs answer **how**; the Drive workspace answers **what** and **why**. The most relevant source documents to read alongside are:

- `02 - Concept/03 - Vision/product-vision.md` &mdash; the scenarios and interaction philosophy
- `02 - Concept/product-principles-questions.md` &mdash; consent, persona boundaries, harm prevention, lifecycle

## Related

- [aenima.io](https://aenima.io) &mdash; public site for the parent company
- `~/Library/CloudStorage/GoogleDrive-anton@chernov.io/My Drive/projects/aenima/` &mdash; research, brand, strategy, and ethics documents (private)

## License

All rights reserved. Not yet open source.
