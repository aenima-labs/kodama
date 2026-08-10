# Kodama &mdash; Worklog

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-08-05
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-08-05 | Anton  | Initial version. Starts tracking the donor onboarding graph + context assembler workstream against the [Product Roadmap](../../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/2026-07-21_Kodama_Product_Roadmap_v1.md), records the roadmap re-sequencing decision, and lists the deferred app/web/QR/auth work so it isn't lost between sessions. |

---

## Purpose

`docs/06-mvp-scope.md` tracks the prototype's definition of done; `docs/05-open-decisions.md` tracks unresolved architectural questions. Neither tracks **progress against the Product Roadmap's phased plan** over time. This document does that: one section per active workstream, each tagged with the roadmap phase it belongs to, its current status, and the files that carry it. Update it as work lands — this is a living log, not a spec.

---

## Roadmap phase status at a glance

| Phase | Name | Status |
|-------|------|--------|
| 1 | Working basics | Largely done (voice loop works); remaining gaps tracked in `06-mvp-scope.md` §"Known open items" |
| 2 | L3 output schema and retrieval | Substantially implemented (markdown + SQLite FTS5/embedding BLOB, hybrid RRF) per roadmap §2; chunking/recency-importance tags/exemplar extraction not started |
| 3 | App functional baseline | Partially done; no formal baseline doc written yet |
| 4 | Guardrail and onboarding foundations | **In progress, re-sequenced &mdash; see below.** Context assembler landing now; guardrail monitor deferred |
| 5 | Donor onboarding | **In progress &mdash; see "Active workstreams" below** |
| 6 | Depth and the slow thinker | Not started (L2 modules exist as reference content only, see below) |
| 7 | Listener experience | Not started |
| 8 | Production hardening | Not started |

---

## Active workstreams

### W-001 &mdash; Donor onboarding graph + harness context assembler

- **Roadmap phases:** Pulls the context-assembler half of Phase 4 forward (ahead of the guardrail monitor) and starts Phase 5 (donor onboarding state machine).
- **Status:** In progress.
- **What:** A declarative, statically-validated onboarding graph (`kodama/onboarding/`) driving the donor's `introduction` → `questionnaire` (L1) → `interview` (L2) journey, executed by a new engine (`backend/internal/onboarding/`) and injected into the agent's prompt each turn by a new harness context assembler (`backend/internal/harness/context/`). Traversal (node visits, time per stage, facts recorded) is persisted as first-class SQLite rows, not reconstructed from logs.
- **Re-sequencing decision (recorded here per the roadmap's own change-control convention, since the roadmap doc itself is Drive-hosted and change-controlled separately):** the roadmap's Phase 4 bundles the context assembler together with the guardrail monitor v1, because the monitor's warnings are meant to be the first real consumer of the assembler. We deliberately split that: onboarding needs the assembler as much as the monitor does (to inject "you are at stage X, ask about Y" per turn), and onboarding was already next in line as Phase 5. Building the assembler now, generic from day one, and feeding it from *two* contributions (the existing session brief, migrated in place, plus the new onboarding-state contribution) de-risks the interface before the monitor becomes its third consumer, rather than co-designing the interface and the monitor's severity-state machine at the same time. The guardrail monitor itself (severity decay, sync safety hook, S0 escalation, flag-event log) remains fully deferred to when Phase 4 is picked back up.
- **Why now:** unblocks a real donor-facing conversation flow (the current interviewer prompt has no notion of stages, consent, or a safety contact) and is a prerequisite for the L1/L2 voice flows in Phase 5/6.
- **Source content landed:** the L0 guardrail spec, L1 instrument overview, L2 Wisdom Protocol (50 questions), and the "Albert" L1 fixture were previously Google-Docs-only. Exported to [docs/reference/](reference/) on 2026-08-05 so they're versioned and diffable; see that folder's per-file headers for source doc ids and the L0-link fix applied to the roadmap itself.
- **Key files:**
  - `kodama/onboarding/` &mdash; YAML graph + instrument + module definitions (data, not code).
  - `kodama/backend/internal/onboarding/` &mdash; loader, validator, frontier engine.
  - `kodama/backend/internal/harness/context/` &mdash; the `Contribution`/`Assembler` interface; [brief.go](../backend/internal/harness/brief.go) migrates onto it.
  - `kodama/backend/internal/data/schema.sql` &mdash; new `onboarding_*` and `questionnaire_responses` tables.
- **Explicitly deferred out of this workstream** (see "Deferred / designed-not-built" below): mobile questionnaire UI, Flutter web target, QR/deep-link handoff, device-pairing auth, the L2 modules as an actual guided voice flow (only the question bank + reference content lands now), and the guardrail monitor.

---

## Deferred / designed-not-built

Design intent for each of these is captured in the onboarding-graph plan; none are implemented yet. Listed here so they aren't lost between sessions:

| Item | Depends on | Notes |
|------|------------|-------|
| Mobile questionnaire UI + status screen | W-001 engine + schema | Reuses `packages/aenima_brand`; voice stays live alongside the form via the same `onboarding_answer` tool. |
| Flutter web target for the donor app | &mdash; | `flutter create --platforms web .`; gate mDNS discovery (`nsd` has no web impl) behind `kIsWeb`. |
| Routing + deep links (`go_router`, `app_links`) | Flutter web target | No router exists today &mdash; only imperative `Navigator.push`. |
| QR handoff + device-pairing auth | Routing + deep links | Retires the static `auth.donor_token`/`listener_token` in `config/base.yaml`; new `accounts`/`devices`/`device_tokens` tables; `POST /v1/handoff` mints a short-lived signed token. |
| L2 interview flow as a guided voice conversation | W-001 | The 50-question bank lands as reference/data now; sequencing them as an actual guided flow (relational/letters/projection last, per the Wisdom Protocol's own rapport ordering) is Phase 6. |
| Guardrail monitor v1 (L0) | Context assembler (W-001) | Severity state + decay, sync safety hook, S0 escalation path, flag-event log. Roadmap Phase 4, second half. |
| Readiness signal gating listener conversations | L2 interview flow | Roadmap Phase 6. |

---

## How to update this document

Add a new `W-NNN` entry when starting a workstream that spans more than one session; update its status in place as it progresses; move it to a short "Shipped" list (add one below when the first workstream completes) once done, rather than deleting it, so the history of what shipped and when survives.
