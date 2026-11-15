# Kodama — Product Surfaces (current)

> **Last updated:** 2026-11-02

Two family surfaces are active, plus the operator platform (Surface 3). Donation is no longer "seed-file only": the donor app creates presences and runs the onboarding graph over voice. The listener app talks to a presence's memorome. See [`docs/06-mvp-scope.md`](06-mvp-scope.md) for the honest working/not-working split.

---

## Surface 1 — Interactive retrieval (listener)

A listener has a voice conversation with a presence. The friend persona grounds every assertion in cited compiled-memorome pages.

### Flow

1. Open `apps/listener/` (macOS or device). Debug mode can switch local mDNS vs hosted `dev.api.kodama.house`.
2. Start a session (`POST /v1/sessions`). The agent worker joins the LiveKit room.
3. Speak. The agent transcribes, searches the compiled memorome (`memorome_search` / `memorome_read`), generates a grounded response, and speaks it back.
4. Repeat. Barge-in cancels in-flight TTS.

### In

| Feature | Status |
|---------|--------|
| Voice in → voice out loop | Working (inbound RTP; outbound TTS data channel) |
| `memorome_search` / `memorome_read` / `memorome_list` | Working (FTS5 + embedding BLOB, RRF) |
| `cite` + provenance binding | Working (listener/friend only) |
| `abstain` | Working |
| Session transcript persisted | Working (SQLite `conversations`) |
| Barge-in | Working |

### Out

| Feature | Why |
|---------|-----|
| NFC tap unlock | No hardware; requires auth infrastructure |
| Presence / recipient access control | Static bearer tokens only |
| Rate limiting / dependency detection | Policy layer deferred |
| Fade / lifecycle state | No lifecycle yet |
| Voice cloning | Needs consent infra |
| Photo reveal card | Needs multi-modal corpus |
| Transcript clip reveal card | Designed; not the current UI |
| Live transcript on the listener screen | Slush item LIS2 (W-018) |
| `recall` backthought | W-003; see [`docs/12-cognition.md`](12-cognition.md) |

---

## Surface 2 — Data donation (donor app + memorome)

Donation is a live voice conversation with the interviewer persona, driven by the onboarding graph (`kodama/onboarding/`), plus a self-portrait form path and presence creation.

The Elias starter memorome (`data/memorome-starter/donor-elias/`) is a hand-authored fixture for local demos. New profiles (including Arnold on GCP dev) are empty scaffolds from `POST /v1/presences`. Marta is retired; `corpus.seed` is a no-op.

### In

| Feature | Status |
|---------|--------|
| Donor Flutter app | Working (TestFlight + local) |
| Presence create / list / delete / settings | Working (`/v1/presences`) |
| Onboarding graph over voice | Working (engine + per-turn context injection of the next unanswered item) |
| L1 self-portrait form + status screen | Working (`/v1/presences/{slug}/onboarding*`; LiveKit stays up under the form) |
| Persona Spec page | Working (`compiled/voice/persona-spec.md` after instruments complete) |
| Elias memorome bootstrap | Working (`uv run inv memorome.bootstrap --donor=donor-elias`) |
| Memorizer ingest | Working (one LLM turn per settled session) |
| Memorome review (compiled + raw) | Working (`memorome_browser_screen.dart`) |
| Photo / video staging upload | Working (staging review + vision draft + Kodama overlay; confirm writes `raw/media/`) |

### Out

| Feature | Why |
|---------|-----|
| Guided L2 interview sequencing | Question bank is data; guided flow is 2027 (roadmap v3 Y4) |
| Media consent management | Deferred |
| Documents / audio / chat-export ingest | Photos and videos only |
| SCHEMA.md enforcement | Prompted, not validated (W-004) |

The longer donation-surface design remains in [`docs/archive/v1-product-surfaces.md`](archive/v1-product-surfaces.md) as historical context.

---

## Surface 3 — Kodama platform

Operator-only. Not a family product; donors and listeners never see it. Hosted as Next.js (`platform/frontend`) by the one Cloud Run service `kodama-platform` at `platform.kodama.house`. The same container runs the catalog API (`cmd/platform`), and Next proxies `/v1` `/auth` `/health` `/ready` to it. Google sign-in (`@kodama.house` / `@aenimalabs.com` operators auto-register). Vocabulary: [`13-glossary.md`](13-glossary.md) "Apps and services".

### In

| Feature | Status |
|---------|--------|
| Presence catalog (register, status, notes, activate) | Working (Postgres catalog; `kodama-api` reads the same rows) |
| Donor / listener invite codes as QR | Working (`POST /v1/admin/presences/{id}/invites`, `POST /v1/invites/{code}/consume`) |
| NFC pad binding (`https://kodama.house/t/{public_id}`) | API working; no platform writer (family apps later) |
| Circumstances eval runs per presence: configure pack, run, log, results | Working (Cloud Run Job `circumstances-run`; results in `eval_runs` / `eval_run_cases`) |
| Two-run comparison by `case_id` | Working |
| Session traces (`/traces`), prompt registry (`/prompts`), versioned presence settings | Working (W-015–W-017) |
| Readable eval case view and run results summary | Not yet (Slush items EVF2, EVF3; case detail is raw JSON today) |

### Out

| Feature | Why |
|---------|-----|
| Donor / listener apps redeeming invites | Hosted web uses QR handoff device tokens; invite-code redeem is still a follow-up |
| NFC tap-to-wake in family apps | `NfcWakeBinder` exists in `kodama_core`, not wired |
| Hosting a separate eval report UI | The platform is the UI; Circumstances stays the runner |
| Memorome search on Postgres | FTS/embeddings stay in SQLite |
