# Kodama — Product Surfaces (current)

> **Last updated:** 2026-12-01

Two family surfaces are active, plus the operator platform (Surface 3). Donation is no longer "seed-file only": the donor app creates presences and runs the onboarding graph over voice. The listener app talks to a presence's memorome. This page describes what each surface does today; planned work is on the [Ænima Labs board](https://github.com/orgs/aenima-labs/projects/1).

---

## Surface 1 — Interactive retrieval (listener)

A listener has a voice conversation with a presence. The friend persona grounds every assertion in cited compiled-memorome pages.

### Flow

1. Open `apps/listener/` (macOS or device). Debug mode can switch local mDNS vs hosted `dev.api.kodama.house`.
2. Start a session (`POST /v1/sessions`). The agent worker joins the LiveKit room.
3. Speak. The agent transcribes, searches the compiled memorome (`memorome_search` / `memorome_read`), generates a grounded response, and speaks it back.
4. Repeat. Barge-in cancels in-flight TTS.

### What it does

| Feature | How |
|---------|-----|
| Voice in → voice out | Microphone as a WebRTC Opus track in; Kodama's voice out on the agent's Opus track `kodama-voice` ([`22-cascade-voice-track.md`](22-cascade-voice-track.md)). Per presence, the cascade (STT → LLM → TTS) or the Gemini Live engine ([`21-gemini-live.md`](21-gemini-live.md)) |
| Fillers while a reply is prepared | Per-presence level `fillers=off\|light\|normal\|heavy` ([`09-latency.md`](09-latency.md) "Filling the silence") |
| `memorome_search` / `memorome_read` / `memorome_list` | FTS5 + embedding BLOB, fused by score; recall placement per presence ([`12-cognition.md`](12-cognition.md) §4.1) |
| `cite` + provenance binding | Listener/friend only; a reply that makes donor claims without citing a page goes to the uncited-claim classifier, which can replace it |
| `abstain` | The guide says the memorome does not answer, instead of guessing |
| Family photos | When the delivered answer cites a page that has a photo, the listener app shows it with its caption |
| Named listeners | A passkey says which listener is holding the device; each named listener has their own Kodama memory |
| Session transcript persisted | SQLite `conversations` |
| Barge-in | Talking over Kodama stops its voice |

---

## Surface 2 — Data donation (donor app + memorome)

Donation is a live voice conversation with the interviewer persona, driven by the onboarding graph (`kodama/onboarding/`), plus a self-portrait form path and presence creation.

The Elias starter memorome (`data/memorome-starter/donor-elias/`) is a hand-authored fixture for local demos. New profiles (including Arnold on GCP dev) are empty scaffolds from `POST /v1/presences`. Marta is retired; `corpus.seed` is a no-op.

### What it does

| Feature | How |
|---------|-----|
| Donor app | Flutter: TestFlight, web (`donor.kodama.house`) and local |
| Presence create / list / delete / settings | `/v1/presences` |
| Onboarding graph over voice | Engine + per-turn context injection of the next step ([`03-architecture.md`](03-architecture.md) "Onboarding graph") |
| L1 self-portrait form + status screen | `/v1/presences/{slug}/onboarding*`; LiveKit stays up under the form |
| Persona Spec page | `compiled/voice/persona-spec.md`, written when the instruments complete |
| Starter memorome bootstrap | `uv run inv memorome.bootstrap --donor=donor-elias` (or `donor-aina`) |
| Memorizer ingest | One LLM pass per settled session; the write tools refuse damaging writes and silent overwrites ([`14-memorome.md`](14-memorome.md) §4) |
| Voids | Template and contradiction voids offered to the interviewer ([`14-memorome.md`](14-memorome.md) §5) |
| Memorome review (compiled + raw, without what listeners said) | `memorome_browser_screen.dart` |
| Photo / video staging upload | Staging review + vision draft + Kodama overlay; confirm writes `raw/media/` |

Only photos and videos can be donated as media; L2 interview modules are not yet a guided sequence.

The longer donation-surface design remains in [`docs/archive/v1-product-surfaces.md`](archive/v1-product-surfaces.md) as historical context.

---

## Surface 3 — Kodama platform

Operator-only. Not a family product; donors and listeners never see it. Hosted as Next.js (`platform/frontend`) by the one Cloud Run service `kodama-platform` at `platform.kodama.house`. The same container runs the catalog API (`cmd/platform`), and Next proxies `/v1` `/auth` `/health` `/ready` to it. Google sign-in (`@kodama.house` / `@aenimalabs.com` operators auto-register). Vocabulary: [`13-glossary.md`](13-glossary.md) "Apps and services".

### What it does

| Feature | How |
|---------|-----|
| Presence catalog (register, status, notes, activate) | Postgres catalog; `kodama-api` reads the same rows |
| Named listeners, passkeys, enrollment links | Platform People panel and `kdctl invites mint`; an enrollment link can be emailed |
| Donor / listener invite codes as QR | `POST /v1/admin/presences/{id}/invites`, `POST /v1/invites/{code}/consume` |
| NFC pad binding (`https://kodama.house/t/{public_id}`) | API only: no platform writer, and the family apps do not read pads yet |
| Circumstances eval runs per presence: configure pack, run, log, results | Cloud Run Job `circumstances-run`; results in `eval_runs` / `eval_run_cases`; case detail is raw JSON |
| Two-run comparison by `case_id` | Platform and `kdctl evals compare` |
| Session traces (`/traces`), prompt registry (`/prompts`), versioned presence settings | Platform pages and `kdctl` |

By design: the platform is the eval UI and Circumstances stays the runner (no separate report UI); memorome search stays in SQLite, not Postgres.
