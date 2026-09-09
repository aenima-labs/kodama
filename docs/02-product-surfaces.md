# Kodama — Product Surfaces (current)

> **Last updated:** 2026-08-17

Two surfaces are active. Donation is no longer "seed-file only": the donor app creates presences and runs the onboarding graph over voice. The listener app talks to a presence's memorome. See [`docs/06-mvp-scope.md`](06-mvp-scope.md) for the honest working/not-working split.

---

## Surface 1 — Interactive retrieval (listener)

A listener has a voice conversation with a presence. The friend persona grounds every assertion in cited compiled-memorome pages.

### Flow

1. Open `apps/listener/` (macOS or device). Debug mode can switch local mDNS vs hosted `api.kodama.house`.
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

### Out

| Feature | Why |
|---------|-----|
| Guided L2 interview sequencing | Question bank is data; flow is Phase 6 |
| Media upload / consent management | Deferred |
| Knowledge Base review | Partial (`memorome_hub_screen.dart`); not the full Phase 6 screen |
| SCHEMA.md enforcement | Prompted, not validated (W-004) |

The longer donation-surface design remains in [`docs/archive/v1-product-surfaces.md`](archive/v1-product-surfaces.md) as historical context.
