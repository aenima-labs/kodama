# Kodama — Cost model

> **Last updated:** 2026-12-01, second pass: three setups at 1, 10 and 100 presences. Replaces the 2 Nov sketch.
> Calculator and inputs: [`research/cost-model/`](../research/cost-model/) (`costs.py`, `inputs.yaml`; measurements and queries in `usage.md`). Change an assumption in `inputs.yaml`, rerun `uv run python research/cost-model/costs.py`, and paste the tables back. `--section summary` prints the table below.
> The sheet: [Kodama Presence Economics](https://claude.ai/artifact/2F8J9cweQFuaYcapMEP44z). It holds the same model with every input editable, our prices and margins, thresholds, timeframes and charts. It was built by `research/cost-model/sheet.py`, and its totals equal `costs.py`'s.

This document covers:
- what a presence costs in each of three setups, at 1, 10 and 100 presences (§1);
- the platform every setup needs, and what it costs scaled to zero (§1.2);
- what a presence costs today, measured (§3);
- what each privacy promise costs (§4), and what changes beyond 100 presences (§5).

All prices are USD unless marked €, and ex VAT. Each price carries its source and the date it was read in `inputs.yaml`. Usage was measured on hosted dev, not taken from bills. A "typical presence" has 12 listener sessions of 10 minutes a month (assumed).

---

## Summary

| setup and option | 1 presence | 10 presences | 100 presences |
|---|--:|--:|--:|
| 1. Mac Studio M5 Ultra 96 GB (gpt-oss-120b, MLX) | $230 ($230) | $1,827 ($183) | $17,799 ($178) |
| 1. ASUS Ascent GX10 (DGX Spark class) 128 GB (gpt-oss-120b, llama.cpp) | $218 ($218) | $1,710 ($171) | $16,625 ($166) |
| 2. Claude Sonnet 5, Anthropic (today) | $71.06 ($71.06) | $213 ($21.26) | $1,121 ($11.21) |
| 2. Claude Haiku 5.5, OpenAI tts-1 instead of ElevenLabs | $45.07 ($45.07) | $73.71 ($7.37) | $422 ($4.22) |
| 3. Open models on Vertex, pay per token (global, not EU) | $43.51 ($43.51) | $58.09 ($5.81) | $453 ($4.53) |
| 3. Our GPU on Cloud Run, RTX PRO 6000, scaled to zero | $60.53 ($60.53) | $218 ($21.81) | $1,181 ($11.81) |
| 3. Our GPU on Compute Engine, RTX PRO 6000, always on, 1-year commitment | $2,539 ($2,539) | $2,548 ($255) | $2,692 ($26.92) |
| Platform as deployed today instead (hosted rows) | +$168 | +$165 | +$125 |

The platform is in every row, scaled to zero (§1.2). The work to get there started on 1 Dec. Until it lands, the hosted rows cost the last line's amount more.

- **At 1–10 presences, the platform and the speech subscription are most of the bill, not the models.**
  - The platform costs $210 a month as deployed and about $42–45 scaled to zero.
  - ElevenLabs' plan steps from $22 to $99 at about 7 presences.
- **Setup 1, a box in each family's home, costs about $170–180 a presence a month from 10 presences up, and $220–230 for a single one.** With one box per family and no sharing, the box is the cost:
  - Mac Studio M5 Ultra: €5.9k ex VAT over three years, plus power.
  - DGX Spark class (ASUS GX10): €5.4k.
  - If the family buys the box, our cost is about $53 a month for all boxes together.
- **Setup 2, today's approach, is $71, $21 and $11 a presence** at 1, 10 and 100. The cheapest third-party mix (Haiku 5.5, OpenAI TTS) is $45, $7.40 and $4.20.
- **Setup 3, only models we run, is cheapest when nobody runs a GPU idle.**
  - Open models served by Vertex per token are the cheapest option at every size: $44, $5.80 and $4.50. They are served from global or US endpoints, not the EU.
  - Our own RTX PRO 6000 on Cloud Run, scaled to zero, costs $61, $22 and $12, but the listener waits for the model to load.
  - An always-on GPU is $2.5k a month whatever the size. It pays off only beyond a few hundred presences (§5).
- **Quality decides, not cost.** No open model has run Kodama's grounding, safety and compile packs. The Aina pilot's 4–8B models failed the memorizer.

---

## 1. Three setups at 1, 10 and 100 presences

### 1.1 What the setups are

| Setup | Where a conversation is processed | What we can promise | Fixed | Grows with use |
|---|---|---|---|---|
| **1. A box in each family's home** | On the family's own machine. Our platform only sets it up, updates it and relays for listeners outside the home | Nothing leaves the house, except relayed audio when listeners are away | One box per family; the control plane | Electricity |
| **2. Hosted, models from third parties** | kodama-api on GCP; models from Anthropic, Google, OpenAI or via OpenRouter; speech from ElevenLabs or OpenAI; LiveKit Cloud | Not used to train models; stored in the EU (§4) | The platform; speech and LiveKit plans | Tokens, speech minutes and characters |
| **3. Hosted, only models we run** | kodama-api on GCP; open-weight models on our GPU on GCP, or served per token by Vertex at most; LiveKit Cloud | No model company outside Google reads a conversation. On our own GPU in the EU, no model company does | The platform; an always-on GPU if we keep one | GPU hours while up, or tokens on Vertex |

The usage behind every number is today's measured shape (§3). That is 1.55 answers a conversation minute, 2.7 model calls an answer, and a memorizer pass after every session.

### 1.2 The platform every setup needs

Every setup needs a control plane:
- accounts, invites and passkeys;
- presence setup and settings, and the catalog;
- the donor and listener apps;
- backups, updates, metrics and evals.

In the hosted setups, kodama-api also carries every conversation.

| USD a month | as deployed, at any size | scaled to zero, at 1 / 10 / 100 presences |
|---|--:|--:|
| kodama-api (Cloud Run, 1 always-on instance, 3 vCPU incl. metrics sidecar) | $149 | billed while up: 0 / $2.81 / $43.09 |
| web apps (2 global HTTPS load balancers, 4 forwarding rules) | $18.25 | 0 (static hosting, no load balancer) |
| catalog (Cloud SQL db-f1-micro, 10 GB) | $9.37 | $9.37 (unchanged; Postgres does not scale to zero) |
| platform + eval catalog (Cloud Run, scale to zero) | $5.00 | $5.00 (unchanged) |
| Artifact Registry (15.7 GiB) | $1.57 | $0.300 (cleanup policy, ~3 GiB kept) |
| Secret Manager, Prometheus, logging, storage | $5.00 | $5.00 (unchanged) |
| Apple Developer Program | $8.25 | $8.25 |
| Google Workspace (2 users) | $14.28 | $14.28 |
| **platform** | **$210** | **$42.20 / $45.01 / $85.29** |

- **kodama-api is most of today's platform bill, and it never sleeps.** It is pinned to one instance (SQLite is a single writer), with CPU always allocated. Its metrics sidecar is billed as another full vCPU. Scaled to zero, it is billed only while a session keeps it up.
- **The web load balancers came with the web apps.**
  - The donor web app brought one global HTTPS load balancer on 31 Aug (`83380f4`).
  - On 5 Oct (`8ad1976`), the listener web app turned it into the `flutter_web` module, one load balancer per site.
  - Each site has an HTTPS rule and an HTTP redirect rule: four forwarding rules in all.
  - GCP bills the first five rules as one flat $0.025 an hour, so merging the two saves nothing. Only static hosting without a load balancer saves the $18.
- **What cannot go to zero:** the Postgres catalog (Cloud SQL), secrets, logs and the stores. That is about $20 a month. Apple and Workspace add $22.
- **The scaled-to-zero column is an estimate until the cost-optimization work reports.** It is a target, not a measurement. It assumes:
  - kodama-api starts in about a minute, SQLite restore included;
  - an idle instance lingers 15 minutes after a session;
  - sessions fall at random between 07 and 21.
- **Evals are left out of every setup.** They cost $32 in the last 30 days, and they are development, not presences.

### 1.3 Setup 1: a box in each family's home

**Why a box costs ~$180 a month (the "$222" of the first pass).** This is computed, not measured:
- The Mac Studio M5 Ultra costs €6,799 in Finland, plus €620 for a UPS and a backup disk. That is €7,419 including VAT.
- Spread over 36 months, that is €206, plus €4.80 of electricity: €211, or $222.
- The first pass kept VAT in. A company that owns the box reclaims it, as on every cloud price here. That makes it **€169, or $177 a month**.
- Over five years it would be €103.
- It is that much per presence because one box serves one family. The box sits idle almost all month: a typical presence talks for two hours.

**What has to run on the box:**
- the reply model;
- the gates;
- STT, TTS and embeddings;
- the memorizer, overnight;
- kodama-api with its SQLite;
- LiveKit (open source);
- the web apps.

Kodama can already run like this:
- the `ollama-local` LLM provider;
- the Whisper sidecar for STT and the Piper sidecar for TTS;
- the Aina pilot ran exactly this way.

Piper's voice is far below ElevenLabs. A better open TTS (Qwen3-TTS, Chatterbox) needs a sidecar of its own.

**Hardware that is enough.** The reply model sets the floor. A model of the gpt-oss-120b class (63 GB at MXFP4) needs at least 96 GB of memory, next to speech and cache.

| box | shop price incl. VAT | with UPS and backup disk, ex VAT | a month | a month, USD | prompt reading / writing, tokens/s | first word of an answer (prefix cached) |
|---|--:|--:|--:|--:|--:|--:|
| Mac Studio M5 Ultra 96 GB (gpt-oss-120b, MLX) | €6,799 | €5,912 | €169 | $177 | 3,955 / 80 | 4 s |
| ASUS Ascent GX10 (DGX Spark class) 128 GB (gpt-oss-120b, llama.cpp) | €6,193 | €5,429 | €158 | $166 | 1,500 / 50 | 8 s |
| Minisforum MS-S1 MAX, AMD Strix Halo 128 GB (gpt-oss-120b, llama.cpp) | €4,299 | €3,920 | €114 | $120 | 400 / 45 | 20 s |

- **The Mac Studio M5 Ultra is the fastest box per euro.** It starts an answer in an estimated ~4 s with the presence's prefix cached.
  - Its write speed is borrowed from the M5 Max (80 tokens/s); no M5 Ultra measurement was found.
  - An M5 Max Mac Studio with 128 GB was not priced and may undercut it, at an estimated ~6 s.
- **DGX Spark-class boxes ("specialised hardware") are enough, and no cheaper.**
  - Prices:
    - The ASUS GX10 is €6,193 (1 TB) and HP's ZGX Nano €6,514.
    - NVIDIA's own DGX Spark costs €10.3k at resellers.
    - The 2026 memory shortage took its US list price from $3,999 to $6,950.
    - The new 64 GB model is too small for this model.
  - Speed: they read prompts at ~1,500 tokens/s and write at ~50, so an answer starts in ~8 s. Today's cascade starts in 3.6–11.5 s.
  - What they add over the Mac:
    - NVIDIA's software stack (vLLM, NVIDIA's speech models);
    - 128 GB, which leaves room for speech and a gate model;
    - two can be linked (~€12.4k) to run a ~300B memorizer model at home.
  - Other GB10 boxes:
    - Jetson AGX Thor (128 GB) lists at $5,499, with no EU price and no measurement.
    - DGX Station GB300 (748 GB, ~$100k) is a server for hundreds of presences, which means sharing.
- **Cheaper boxes are too slow or too small.**
  - AMD Strix Halo (Minisforum MS-S1 MAX, €4,299) reads prompts at ~400 tokens/s, so an answer starts in ~20 s.
  - A Mac mini tops out at 64 GB.
  - A 30B-class model would fit them, if one passes the packs.
- **The memorizer is the hard job at home.** On a 96–128 GB box it must run on the reply model's class, and the pilot's smaller models failed at it. A model of the size the evidence points to (100–300B) needs 256 GB: a Mac Studio M5 Ultra with 256 GB (not priced), or two linked GB10 boxes.

**The platform still exists.**
- The control plane:
  - registers presences and sets up and updates the boxes;
  - keeps encrypted backups;
  - mints invites.
- It runs scaled to zero with no voice traffic ($42).
- A small VM relays audio for listeners outside the home and gives us a support tunnel ($10).

Heirs rarely live in the donor's house. So a "disconnected" box serves only listeners on its home network. Sign-in also needs rework there: passkeys today rely on `kodama.house` being reachable.

| option | 1 presence | 10 presences | 100 presences |
|---|--:|--:|--:|
| Mac Studio M5 Ultra 96 GB (gpt-oss-120b, MLX) | $230 ($230) | $1,827 ($183) | $17,799 ($178) |
| ASUS Ascent GX10 (DGX Spark class) 128 GB (gpt-oss-120b, llama.cpp) | $218 ($218) | $1,710 ($171) | $16,625 ($166) |
| Minisforum MS-S1 MAX, AMD Strix Halo 128 GB (gpt-oss-120b, llama.cpp) | $172 ($172) | $1,248 ($125) | $12,010 ($120) |

- **The box is the bill at every size.** The platform and relay are $53 a month in all.
- **If the family buys the box (€6.2–6.8k including VAT), our cost is that $53 a month, whatever the number of boxes.** Setup, delivery, support visits and replacements are not priced.

### 1.4 Setup 2: hosted, models from third parties

kodama-api on GCP; models bought per token from the labs or through OpenRouter; speech from ElevenLabs or OpenAI; LiveKit Cloud on the cheapest plan that covers the minutes.

| option | 1 presence | 10 presences | 100 presences |
|---|--:|--:|--:|
| Claude Sonnet 5, Anthropic (today) | $71.06 ($71.06) | $213 ($21.26) | $1,121 ($11.21) |
| Gemini 3.8 Flash, Vertex (2027 price) | $68.35 ($68.35) | $185 ($18.55) | $849 ($8.49) |
| Claude Haiku 5.5, Anthropic | $65.98 ($65.98) | $162 ($16.18) | $613 ($6.13) |
| GLM-5.3-Flash via OpenRouter | $66.03 ($66.03) | $162 ($16.23) | $617 ($6.17) |
| Claude Haiku 5.5, OpenAI tts-1 instead of ElevenLabs | $45.07 ($45.07) | $73.71 ($7.37) | $422 ($4.22) |

- **At 1–10 presences the reply model hardly matters.** The platform ($42–45) and the ElevenLabs plan are most of it:
  - ElevenLabs Creator ($22) covers about 7 typical presences.
  - 10 presences need Pro ($99); 100 need Scale ($299).
- **OpenAI tts-1 instead of ElevenLabs halves the bill at 10 presences** ($74 against $162 on the same model). The cost is voice quality, and the Daniel voice of `slush-aina`.
- **The reply model matters from ~100 presences.** At 100, Sonnet 5 is $1,121, Gemini 3.8 Flash $849, and Haiku 5.5 or GLM-5.3-Flash about $615.
- **OpenRouter adds 5.5% on credit purchases and no markup on model prices.**
  - Zero-data-retention routing is on every plan. EU-only routing is for Business and Enterprise accounts.
  - It serves a stateless Responses API, and Kodama's `openai` provider sends stateless Responses calls to a configurable base URL. So OpenRouter may work without new code. Not tried.

### 1.5 Setup 3: hosted, only models we run (Vertex at most)

Three ways to run open-weight models without a third-party model company:

- **Open models on Vertex, per token.** Google serves the weights, and we pay per token:
  - gpt-oss-120b at $0.09 / $0.36 per M tokens;
  - DeepSeek-V4.1-Flash at $0.30 / $1.20 (preview) for the memorizer;
  - Google's STT and Chirp 3 HD voices, in the EU, with 1M characters of TTS free each month.
- **Our GPU on Cloud Run, scaled to zero.** One RTX PRO 6000 (96 GB) runs the reply model, the gates and speech. It is billed while up: $1.315 an hour, plus the 20 vCPU and 80 GiB it must have, $3.19 in all.
  - Each session keeps it up ~28 minutes: a start, 10 minutes of talk and the idle tail.
  - That is 6 hours a month at 1 presence, 52 at 10 and 309 at 100.
  - An L4 (24 GB, $1.05 an hour in all) is cheaper but holds a ~30B model at most.
- **Our GPU on Compute Engine, always on.** One g4-standard-48 with a 1-year commitment costs $2,497 a month. A second machine, for redundancy, doubles it.

On our own GPU, the memorizer goes to DeepSeek-V4.1-Flash on Vertex, at about $0.05 a session. Its compile needs a bigger model than the card holds next to the reply model. Running it on the card instead, on gpt-oss-120b, is the pilot's open question.

| option | 1 presence | 10 presences | 100 presences |
|---|--:|--:|--:|
| Open models on Vertex, pay per token (global, not EU) | $43.51 ($43.51) | $58.09 ($5.81) | $453 ($4.53) |
| Our GPU on Cloud Run, RTX PRO 6000, scaled to zero | $60.53 ($60.53) | $218 ($21.81) | $1,181 ($11.81) |
| Our GPU on Cloud Run, L4, scaled to zero (a model of ~30B at most) | $48.62 ($48.62) | $106 ($10.58) | $519 ($5.19) |
| Our GPU on Compute Engine, RTX PRO 6000, always on, 1-year commitment | $2,539 ($2,539) | $2,548 ($255) | $2,692 ($26.92) |
| Same, two machines for redundancy | $5,036 ($5,036) | $5,044 ($504) | $5,188 ($51.88) |

- **Open models on Vertex are the cheapest option in this document at every size.** But:
  - Google serves them only from global or US endpoints, so the conversation leaves the EU;
  - their endpoints speak chat completions, which no Kodama provider does yet;
  - Chirp 3 HD voices are not ElevenLabs.
- **Scaled to zero, our own GPU costs about what today's stack costs.** It is $61 at 1 presence, $22 a presence at 10 and $12 at 100.
  - In the EU, Cloud Run offers the RTX PRO 6000 only in `europe-west4` (Netherlands). The L4 is also in `europe-west1`.
  - The catch is the cold start. Google publishes a ~5 s instance start, but loading ~65 GB of weights takes minutes (not measured). So the app must wake the GPU when it opens, and the first listener of the evening still waits.
  - Kodama can drive it today through the Ollama provider and the Whisper and Piper sidecars. Ollama serves one conversation well and many poorly; at 100 presences, about one conversation runs at a time.
- **An always-on GPU is $2.5k a month from the first presence.** One card carries an estimated ~2,800 typical presences, so it pays off only at scale (§5).

### 1.6 Where the money goes, at 10 presences

| option | lines | total |
|---|--:|--:|
| Claude Sonnet 5, Anthropic (today) | platform $45.01; LiveKit Cloud plan 0; ElevenLabs plan $99.00; models and speech, per use $68.64 | $213 |
| Open models on Vertex, pay per token (global, not EU) | platform $45.01; LiveKit Cloud plan 0; models and speech, per use $13.07 | $58.09 |
| Our GPU on Cloud Run, RTX PRO 6000, scaled to zero | platform $45.01; LiveKit Cloud plan 0; GPU $167; memorizer $5.98 | $218 |
| Mac Studio M5 Ultra 96 GB (gpt-oss-120b, MLX) | platform (control plane only) $42.20; relay and remote support $10.38; boxes $1,775 | $1,827 |

### 1.7 What decides

- **At 1 and 10 presences, every hosted option except an always-on GPU costs $44–220 a month in total once the platform is scaled to zero.** A box in each home costs 8–30 times more per presence, unless the family buys it.
- **Two things decide among the hosted setups:**
  - the privacy promise (§4);
  - whether open models pass Kodama's packs: grounding, safety, and the memorizer's compile.
- **At 1–10 presences, scaling the platform to zero saves more than any model choice:** $165–168 a month.
- **Measure before deciding:**
  - how long the GPU takes to wake with the model loaded;
  - a real 10–20 minute session;
  - the quality test (§6).

### 1.8 Margins at our prices

The prices are from the INSEAD deck (v6, 10 Nov):
- a capture fee of €9,999, against €4,550 to deliver it;
- €999 a year, flat;
- a 10% partner fee where the law permits;
- a running cost the deck assumes at €180 a year per presence.

That leaves:
- **€74.93 a month per presence from the annual fee**, after the partner fee;
- **€4,449 of margin on each capture**.

The [sheet](https://claude.ai/artifact/2F8J9cweQFuaYcapMEP44z) works this out for every option. It converts dollars at 1.11 to the euro, the rate on the November GCP bill. The platform is scaled to zero.

| Running cost / margin per presence a month (€) | 1 presence | 10 presences | 100 presences |
|---|--:|--:|--:|
| Sonnet 5 (today) | 64.76 / 10.17 | 19.23 / 55.69 | 10.10 / 64.82 |
| Haiku 5.5 + OpenAI TTS | 41.34 / 33.59 | 6.71 / 68.21 | 3.81 / 71.11 |
| Open models on Vertex | 39.93 / 34.99 | 5.31 / 69.62 | 4.09 / 70.83 |
| Own GPU, scaled to zero | 55.26 / 19.66 | 19.72 / 55.21 | 10.64 / 64.28 |
| Own GPU, always on | 2,288 / −2,214 | 229.59 / −154.66 | 24.26 / 50.67 |
| GX10 at home | 205.93 / −131.01 | 162.64 / −87.72 | 158.31 / −83.39 |
| Mac Studio at home | 217.11 / −142.19 | 173.82 / −98.90 | 169.49 / −94.57 |

- **Every hosted option except an always-on GPU earns a running margin from the first presence.** The deck's €180 a year holds:
  - from 20 presences on today's stack;
  - from 3–5 on open models, or on Haiku with OpenAI's voice.
- **An always-on GPU pays for itself from about 50 presences.** It meets the deck's €180 a year from about 200.
- **A home box never pays for itself from the annual fee.** It costs €158–169 a month against €75. Two ways out:
  - put the box in the capture fee, which would then be about €16,000–16,600 to keep today's capture margin;
  - or have the family buy the box.
- **On the deck's plan (15 to 1,200 new donors a year):**
  - Every hosted option keeps a gross margin of 45–49%, against the deck's 50–52%.
  - The model reproduces the deck's revenue. With the deck's own €180 a year it gives 46–47%, so the gap lies in how the partner fee and the €400 reserve are counted, not in running costs.
  - Home boxes take the margin down to 29–39%, falling as the fleet grows.
- **Five years at 10 presences** costs in total:
  - €3.2k on open models on Vertex;
  - €11.5k on today's stack;
  - €11.8k on our own GPU scaled to zero;
  - €116k for GX10 boxes, two per family over five years;
  - €138k for an always-on GPU.

**Thresholds** (presences; Thresholds sheet):
- **ElevenLabs:**
  - the Creator plan is full at 7.6 presences;
  - the Pro plan at 34;
  - the Scale plan at 103.
- **LiveKit:** the Build plan is full at 21.
- **Google TTS:** the free characters run out at 14.
- **Cloud Run:** the free tier of a scaled-to-zero kodama-api runs out at about 6.
- **Own GPU scaled to zero:** cheaper than today's stack from 150.
- **Own GPU always on:**
  - cheaper than today's stack from 300;
  - never cheaper than a scaled-to-zero GPU below 2,000, because a scaled-to-zero GPU is up only within the 14 active hours a day;
  - one GPU carries an estimated ~2,800 presences.

---

## 2. Units

| Unit | What | Source |
|---|---|---|
| **Answer turn** | A listener asks, the guide answers: STT, the gates, the reply model with its tool loop, TTS | Measured on hosted dev, 14–16 Nov |
| **Session** | One conversation. Adds a greeting; after it ends, the memorizer folds it into the listener's compiled folder | Measured |
| **Conversation minute** | 1.55 answer turns: a 3.8 s question, ~3 s wait, a ~27 s answer (380 characters at 14 a second), a 5 s pause | Question, answer length and speech rate measured; pauses assumed |
| **Presence-month** | Listener sessions in a month: light 4 × 8 min, typical 12 × 10 min, heavy 38 × 14 min | Assumed |
| **Sitting** | One donor interview of 45 min, then a memorizer compile | Assumed; one hosted sitting so far |

The measurements come from the usage counters kodama-api already exports to Managed Prometheus (`kodama_model_tokens_total` and friends), split by presence, component and model. No kdctl sign-in or billing export was needed. Window and queries: [`research/cost-model/usage.md`](../research/cost-model/usage.md).

---

## 3. Today: hosted models, measured

### 3.1 One answer

Measured on `slush-aina`, which ran the Sonnet 5 cascade with ElevenLabs Turbo v2.5, whisper-1 and the memorizer on Gemini 3.8 Flash:
- A Sonnet 5 call reads **10,348 input tokens, 70% of them from cache**, and writes 131.
- An answer takes **2.7 calls**: search, read, cite, and speculation that starts before the gates finish.
- That makes the "27k Sonnet tokens a turn" of `18-slush-runbook.md`.

Gemini 3.8 Flash is priced at its 2027 list price ($1.50 / $0.15 / $7.50 per M tokens), because the introductory half price ends on 31 Dec 2026. Other reply models are priced on the same token shape, with 30% fewer tokens for non-Claude tokenizers.

| USD | Cascade, Claude Sonnet 5 (today) | Cascade, Gemini 3.8 Flash (2027 price) | Cascade, GPT-5.6 Luna | Cascade, Claude Haiku 5.5 | Gemini 3.8 Live (15-turn session) |
|---|--:|--:|--:|--:|--:|
| reply model | $0.028 | $0.014 | $0.0019 | $0.0014 | — |
| Live model | — | — | — | — | $0.021 |
| gates | $0.0007 | $0.0007 | $0.0007 | $0.0007 | $0.0007 |
| STT | $0.0004 | $0.0004 | $0.0004 | $0.0004 | — |
| TTS | $0.015 | $0.015 | $0.015 | $0.015 | — |
| embeddings | <$0.0001 | <$0.0001 | <$0.0001 | <$0.0001 | <$0.0001 |
| **answer turn** | **$0.044** | **$0.030** | **$0.018** | **$0.018** | **$0.021** |
| LiveKit per minute | $0.0010 | $0.0010 | $0.0010 | $0.0010 | $0.0010 |
| **per conversation minute** | **$0.070** | **$0.048** | **$0.029** | **$0.028** | **$0.034** |
| greeting (per session) | $0.016 | $0.011 | $0.0067 | $0.0065 | $0.0088 |
| memorizer (per session) | $0.109 | $0.109 | $0.109 | $0.109 | $0.109 |
| **10-minute session** | **$0.823** | **$0.597** | **$0.408** | **$0.400** | **$0.459** |

- **On Sonnet 5, the reply model is two thirds of an answer and TTS a third.** On any cheaper reply model, ElevenLabs becomes the largest line.
- **The gates cost almost nothing**: $0.0007 an answer for all five (addressing, advice, greeting, uncited-claim, turn-complete).
- **The memorizer costs as much per session as two and a half answers.**
  - Every listener session is compiled into that listener's folder, even a session with one question.
  - Measured: 43k–376k input tokens a session. A pass took 13–22 calls on 14–16 Nov and 2–4 calls from 24 Nov. The model uses 150k.
- **Gemini Live is cheap on short sessions, and its cost grows with length.**
  - Vertex bills the whole session context on every turn, earlier audio included.
  - $0.009 a turn on the measured 4-turn sessions; $0.021 averaged over a 15-turn one.
  - It runs only in `us-central1`.
- **A self-hosted model only has to match today's latency, not beat it.** On dev, the cascade's answer starts 3.6–11.5 s after the question, with a filler at ~2.6 s (`21-gemini-live.md`).

### 3.2 Per presence and month

Listeners only, no donor activity. Usage cost, before any fixed cost or plan.

| profile | Cascade, Claude Sonnet 5 (today) | Cascade, Gemini 3.8 Flash (2027 price) | Cascade, GPT-5.6 Luna | Cascade, Claude Haiku 5.5 | Gemini 3.8 Live (15-turn session) |
|---|--:|--:|--:|--:|--:|
| light: 4 sessions, 32 min | $2.74 | $2.01 | $1.40 | $1.37 | $1.56 |
| typical: 12 sessions, 120 min | $9.88 | $7.16 | $4.89 | $4.80 | $5.51 |
| heavy: 38 sessions, 532 min | $41.89 | $29.93 | $19.93 | $19.52 | $22.63 |

On Sonnet 5, a typical presence is **about $10 a month in usage**: reply model 54%, TTS 29%, memorizer 13%, everything else 4%. The December bill is lower than these figures, because the memorizer still runs at Flash's introductory price.

### 3.3 Building a presence

A donor's interviews are a one-off cost per presence. The assumptions:
- 20 sittings of 45 minutes.
- The donor speaks three quarters of the time.
- 27 interviewer questions a sitting.
- A compile of 300k input tokens. The Aina pilot measured 110k at 28–69 pages, and it grows with the memorome.

|  | per sitting | 20 sittings |
|---|--:|--:|
| interviewer model | $0.759 | $15.18 |
| STT (donor speech) | $0.203 | $4.05 |
| TTS (questions) | $0.162 | $3.24 |
| memorizer compile | $0.234 | $4.68 |
| LiveKit | $0.045 | $0.900 |
| **total** | **$1.40** | **$28.05** |

About **$1.40 a sitting and $28 a presence** in setup 2. The interviewer's model calls dominate. STT stays cheap even for long answers, because whisper-1 is $0.006 a minute. On a home box, building a presence costs only the box's time.

### 3.4 Fixed costs, as deployed

The platform as it runs on hosted dev, with today's subscriptions. One environment: prod is not deployed, and would add a second copy of the GCP lines.

|  | USD a month |
|---|--:|
| kodama-api (Cloud Run, 1 always-on instance, 3 vCPU incl. metrics sidecar) | $149 |
| web apps (2 global HTTPS load balancers, 4 forwarding rules) | $18.25 |
| catalog (Cloud SQL db-f1-micro, 10 GB) | $9.37 |
| platform + eval catalog (Cloud Run, scale to zero) | $5.00 |
| Artifact Registry (15.7 GiB) | $1.57 |
| Secret Manager, Prometheus, logging, storage | $5.00 |
| **GCP, one environment** | **$188** |
| LiveKit Cloud (build) | 0 |
| ElevenLabs (creator) | $22.00 |
| Apple Developer Program | $8.25 |
| Google Workspace (2 users, EUR at ~1.05) | $14.28 |
| Evals on hosted models (last 30 days, realtime calls only) | $32.38 |
| **Fixed, per month** | **$265** |

- **The metrics sidecar is a third of the Cloud Run bill.** kodama-api runs with CPU always allocated, and Cloud Run bills every container's limit. That is 2 vCPU for kodama-api plus 1 vCPU for the Managed Prometheus collector, about $47 a month for the collector alone.
- **The two web apps' load balancers cost $18 a month** (four global forwarding rules) to serve static files (§1.2).
- **Evals are the one variable line among the fixed costs.** Eval clones start with a cold cache (4% cached, against 70% in real sessions), so each Sonnet 5 eval call costs about twice a real one. Circumstances' own judge calls run on top of this and are not counted.
- **Storage is negligible.** The app-data bucket, holding every memorome and the Litestream replica, is 59 MiB.

### 3.5 Scale, as deployed

Typical presences on today's Sonnet 5 cascade with the platform as deployed, LiveKit and ElevenLabs on the cheapest plan that covers the volume. "Peak at once" assumes the evening peak hour carries 15% of a day's minutes.

| presences | minutes | peak at once | GCP | LiveKit | ElevenLabs | other fixed | models (usage) | total a month | per presence |
|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| 10 | 1,200 | 0.1 | $188 | 0 (build) | $99.00 (pro) | $54.91 | $68.64 | **$410** | $41.03 |
| 100 | 12,000 | 1.0 | $188 | $50.00 (ship) | $299 (scale) | $54.91 | $686 | **$1,278** | $12.78 |
| 1,000 | 120,000 | 10.0 | $188 | $95.00 (ship) | $2,896 (business+) | $54.91 | $6,864 | **$10,098** | $10.10 |
| 10,000 | 1,200,000 | 100.0 | $188 | $860 (scale) | $28,962 (business+) | $54.91 | $68,637 | **$98,702** | $9.87 |

- **Below ~100 presences, fixed costs dominate.** Above that, the cost per presence settles at ~$10 a month, almost all of it usage.
- **Concurrency stays small.** 1,000 typical presences are about 10 conversations at once at peak, and that number drives every self-hosting result.
- **The single kodama-api instance is the first wall, before cost.** SQLite pins it to one instance, and nobody has measured how many voice sessions it carries. CPU idles at 2% and peaked at 38% during the 11 Nov eval bursts (`usage.md`).

### 3.6 Cheapest levers, hosted

| Lever | Saves | Cost |
|---|--:|---|
| Platform scaled to zero (§1.2) | $125–168 a month fixed | kodama-api starts on demand; SQLite restore on start |
| Web apps on static hosting instead of two global load balancers | $18 a month fixed | A deploy change |
| Collector sidecar 1 vCPU → 0.25, or gone | ~$35–47 a month fixed | Check it keeps up |
| TTS ElevenLabs Turbo ($0.04 / 1k chars) → OpenAI tts-1 ($0.015) or Deepgram Aura-2 ($0.03) | 7–18% of a typical presence; at 10 presences, the $99 plan | Voice quality; slush-aina's Daniel voice is ElevenLabs |
| Reply model Sonnet 5 → Gemini 3.8 Flash | ~28% of a typical presence | Grounding and safety packs must pass again |
| Reply model → GPT-5.6 Luna or Haiku 5.5 | ~50% | Same, and a larger quality risk |
| Reply model and memorizer → open models (Mistral EU, OpenRouter, Vertex) | ~60% | Same, and more private (§4.1) |
| Memorizer: fewer calls a pass, or skip sessions with nothing new | up to 13% | The 24 Nov passes already took 2–4 calls |

---

## 4. Privacy: what each promise costs

Today, a listener's words and the donor's memories go to five US companies:
- Anthropic, with global inference.
- OpenAI.
- Google Vertex: the global endpoint, and Live in `us-central1`.
- ElevenLabs.
- LiveKit Cloud.

None of them trains on API data. The memorome itself stays in GCS in `europe-west1`.

| Tier | Who processes a conversation | What we can promise | Cost against today |
|---|---|---|---|
| **0. Today** | Anthropic, OpenAI, Google (global; Live in Iowa), ElevenLabs, LiveKit Cloud (nearest edge). Memorome stored in Belgium | Not used to train models. Stored in the EU. Processed wherever the providers run it | — |
| **1. Same providers, EU endpoints** | Gemini and Claude on Vertex EU regions, gates moved off OpenAI, ElevenLabs EU residency, LiveKit pinned to Frankfurt. No Gemini Live | Processed in the EU, not used for training. Still US companies, under the CLOUD Act | +10% on Vertex tokens. ElevenLabs EU residency is Enterprise only (no public price). LiveKit pins on request |
| **2. Open models from an EU company** | Mistral (France) serves open-weight models on its EU endpoint with zero retention; speech as in tier 1 or on our own GPU | No US AI company reads a conversation, once speech has moved too | Cheaper than today (§4.1) |
| **3. Our GPUs** | Our own containers on a rented machine: GCP (setup 3), Hetzner (Germany), Verda (Finland) or Nebius (Netherlands) | No AI company reads a conversation; the host runs the machine | Scaled to zero, about today's cost (§1.5); always on, $2.5k a month and up (§5) |
| **4. A machine we own** | In the family's home (setup 1), or in our office or rack | Home: nothing leaves the house. Office: nothing leaves our machine | Hardware bought once (§1.3, §5) |

Open models on Vertex per token (setup 3) sit between tiers 0 and 3. Google is already our cloud, but those models run only on global or US endpoints.

What was checked on 1 Dec:
- **Vertex:** Claude has EU regional and EU multi-region endpoints; the multi-region one has been in preview since April 2026. Google's residency page did not show whether Sonnet 5 itself is served from `europe-west1`. The open models (gpt-oss-120b, DeepSeek, GLM) are global or `us-central1` only.
- **ElevenLabs:** EU residency runs on separate endpoints, for Enterprise customers only.
- **LiveKit Cloud:** the EU region is Frankfurt, and support enables traffic pinning per project.
- **Mistral:** the EU endpoint costs +10%. Zero retention is given on request, for pay-as-you-go stateless calls. Mistral's own models are on the EU endpoint; it was not confirmed whether GLM-5.3-Flash is served there too.
- **OpenRouter:** zero retention on every plan; EU-only routing for Business and Enterprise.

### 4.1 Tiers 1 and 2, priced

| USD | Sonnet 5 on Vertex EU | Gemini 3.8 Flash on Vertex EU | GLM-5.3-Flash, Mistral EU | Mistral Small 4, Mistral EU |
|---|--:|--:|--:|--:|
| reply model | $0.031 | $0.015 | $0.0017 | $0.0037 |
| gates | $0.0007 | $0.0007 | $0.0007 | $0.0007 |
| STT | $0.0004 | $0.0004 | $0.0006 | $0.0006 |
| TTS | $0.015 | $0.015 | $0.015 | $0.015 |
| **answer turn** | **$0.047** | **$0.032** | **$0.018** | **$0.020** |
| memorizer (per session) | $0.120 | $0.120 | $0.013 | $0.013 |
| **typical presence, a month** | **$10.55** | **$7.56** | **$3.73** | **$4.12** |

- **Pinning today's providers to the EU costs ~7%**: $10.55 a typical presence against $9.88. Moving to Flash at the same time makes it cheaper than today.
- **Open models from Mistral EU cost a third of today**, because GLM-5.3-Flash and Mistral Small 4 are ~10× cheaper than Sonnet 5 per token. The memorizer drops from $0.11 to $0.013 a session. ElevenLabs is then most of the bill.
- **Speech is the hard part of every private tier.** The tiers then differ in their privacy:
  - Tier 1 keeps ElevenLabs. Its EU residency is an Enterprise contract with no public price.
  - Tier 2 is only "no US AI company" once STT is on Mistral (Voxtral, English only) and TTS runs on a GPU of ours.
  - The cheapest TTS GPU is an L4 on Cloud Run, scaled to zero, at $1.05 an hour while up.

---

## 5. Beyond 100 presences (for later)

The 1,000-presence analysis comes later. This section keeps what the first pass found, so it need not be redone.

### 5.1 Which open models could do each job

From the model cards (Hugging Face, read 1 Dec). No public benchmark measures grounding or citation, so Kodama's own packs are the test.

| Job | Needs | Candidates (licence) | Hardware |
|---|---|---|---|
| Reply model | Tool calls, grounding, first token in a few seconds on a cached prefix | **gpt-oss-120b** (Apache-2.0, 117B / 5.1B active: the most mature tool calling, fastest decode); **Qwen3.5-122B-A10B** (Apache-2.0; higher on τ² and BFCL); Gemma 4 31B (Apache-2.0) | One 96 GB card |
| Memorizer | 100–375k tokens a session; many tool calls writing YAML-fronted pages | **GLM-5.3-Flash** (MIT, 320B / 18B active, best tool-use scores in its class); DeepSeek-V4-Flash (MIT, 284B / 13B); Qwen3.5-122B-A10B. gpt-oss-120b's 131k context is tight | 2–4 H100/H200 self-hosted, or an API at ~$0.01–0.05 a session |
| Gates | A yes or no in under 0.5 s | Qwen3.5-4B, Gemma-4-E4B, gpt-oss-20b (Apache-2.0) | The reply model's card |
| STT | Streaming English; later Finnish | Voxtral-Mini-4B-Realtime (Apache-2.0, English only); Parakeet-tdt-0.6b-v3 (CC-BY-4.0, Finnish WER 13%) | The same card |
| TTS | Natural, a voice from a consented sample | Qwen3-TTS-1.7B (Apache-2.0, clones from 3 s, English); Chatterbox Multilingual (MIT, Finnish, watermarked) | The same card |
| Embeddings | Page search | Qwen3-Embedding-0.6B (Apache-2.0); Granite-embedding-311M-R2 for Finnish | CPU or the same card |

Licences to avoid:
- **Non-commercial:** Voxtral-4B-TTS, MiniMax M2.7 and jina-v5.
- **Research only:** VibeVoice.
- **Revenue cap:** Mistral-Medium-3.5's licence gives no rights at all above $20M of revenue a month.

The pilot's lesson matches the published evidence. Tool use at the level of GPT-5-mini starts with 100–300B mixture-of-experts models that have at least 10B active parameters. So the memorizer is the job least likely to fit on our own card.

### 5.2 Always-on GPUs, and where to rent them

One replica is one RTX PRO 6000 (96 GB). It runs everything except the memorizer, which goes to GLM-5.3-Flash on Mistral EU at $0.013 a session:
- gpt-oss-120b (MXFP4, ~65 GB) for replies;
- STT, TTS, embeddings and the gates.

Capacity is estimated from benchmarks of gpt-oss-120b on this card:
- Generation runs at ~3,400 tokens/s of prompt reading and 30 tokens/s per stream.
- Eight streams run at once.
- An answer keeps a stream busy for 11 s of its 39 s.

| machine | one, a month | conversations at once | typical presences at peak | break-even vs Sonnet 5 (2 replicas) | vs Flash 2027 | vs GLM-5.3-Flash, Mistral EU |
|---|--:|--:|--:|--:|--:|--:|
| GCP g4-standard-48, 1x RTX PRO 6000 96 GB, europe-west1, on demand | $3,613 | 28 | 2,830 | 752 | 1,049 | 2,090 |
| GCP g4-standard-48, 1-year commitment | $2,497 | 28 | 2,830 | 520 | 724 | 1,444 |
| Verda (Finnish), 1x RTX PRO 6000, on demand | $2,175 | 28 | 2,830 | 453 | 631 | 1,258 |
| Nebius (Netherlands), 1x RTX PRO 6000, on demand | $1,314 | 28 | 2,830 | 274 | 381 | 760 |
| Hetzner GEX63 (German), 1x RTX PRO 6000 Max-Q, monthly | $1,029 | 28 | 2,772 | 214 | 299 | 595 |

- **Two replicas are the floor once families depend on it.** One machine would be a single point of failure for every presence on it.
- **Where to rent:**
  - Hetzner and Nebius cost a third of Google's on-demand price for the same card.
  - Verda is Finnish.
  - Google, Modal and RunPod are US companies even in EU regions.
- **Prefix caching is mandatory, not an optimisation.**
  - One user at 32k context gets a first token in 3.0 s cold. Five users at once with no cache hits wait 8.2 s each.
  - A presence's 20k-token prefix takes ~0.75 GB of cache, so about 30 presences stay hot next to the weights.
  - The prefix has to be loaded when a listener opens the app, before the first question.
- **The capacity estimate is the softest number in this document.** Halve it, and one card still carries ~1,400 typical presences. A load test on the chosen model replaces it.

### 5.3 A machine we own, shared

The same boxes as §1.3, and workstations, if one machine serves many presences. Ex VAT, 36 months.

| machine | bought for | a month | first word, cold 25k prompt | conversations at once | typical presences it carries | per presence when full | hosted Sonnet 5 presences it equals | Mistral EU presences it equals |
|---|--:|--:|--:|--:|--:|--:|--:|--:|
| Mac Studio M5 Ultra 96 GB (gpt-oss-120b, MLX) | €7,419 incl. VAT | €169 | 6.2 s | 4 | 363 | €0.47 | 18 | 51 |
| ASUS Ascent GX10 (DGX Spark class) 128 GB (gpt-oss-120b, llama.cpp) | €6,813 incl. VAT | €158 | 17 s | 3 | 291 | €0.54 | 17 | 48 |
| Minisforum MS-S1 MAX, AMD Strix Halo 128 GB (gpt-oss-120b, llama.cpp) | €4,919 incl. VAT | €114 | 60 s | 2 | 155 | €0.73 | 12 | 35 |
| Workstation, 1x RTX PRO 6000 Max-Q 96 GB (gpt-oss-120b, vLLM) | €22,648 incl. VAT | €539 | 7 s | 28 | 2,830 | €0.19 | 59 | 164 |
| Workstation, 2x RTX PRO 6000 Max-Q (vLLM) | €40,829 incl. VAT | €969 | 7 s | 57 | 5,660 | €0.17 | 106 | 294 |

- **A workstation of ours with two RTX PRO 6000 cards costs about €970 a month.**
  - It carries an estimated 57 conversations at once.
  - It equals the model bill of ~105 Sonnet 5 presences, or ~295 Mistral EU ones.
  - Bought, it is cheaper than renting two cards from Hetzner (about €2,000 a month).
  - It needs a second site or a cloud fallback before families depend on it.
- **A shared Mac Studio would carry an estimated ~360 typical presences.** That is the multitenancy the home setup rules out.

### 5.4 Every tier, from 10 to 10,000 presences

The first pass's table, with the platform as deployed.

| tier | 10 presences | 100 presences | 1,000 presences | 10,000 presences |
|---|--:|--:|--:|--:|
| 0. Today: Sonnet 5, ElevenLabs, US providers | $410 ($41.03) | $1,278 ($12.78) | $10,098 ($10.10) | $98,702 ($9.87) |
| 1. Gemini 3.8 Flash on Vertex EU | $387 ($38.70) | $1,046 ($10.46) | $7,776 ($7.78) | $75,489 ($7.55) |
| 2. GLM-5.3-Flash from Mistral EU | $349 ($34.88) | $663 ($6.63) | $3,948 ($3.95) | $37,202 ($3.72) |
| 3. Own GPUs: Hetzner GEX63 (German), 2+ replicas | $2,303 ($230) | $2,366 ($23.66) | $2,549 ($2.55) | $6,743 ($0.674) |
| 3. Own GPUs: Nebius (Netherlands), 2+ replicas | $2,872 ($287) | $2,936 ($29.36) | $3,118 ($3.12) | $7,882 ($0.788) |
| 3. Own GPUs: GCP g4-standard-48, 2+ replicas | $7,471 ($747) | $7,535 ($75.35) | $7,717 ($7.72) | $17,080 ($1.71) |
| 4. Our machine: 2x RTX PRO 6000 Max-Q, owned, pairs as needed | $1,262 ($126) | $1,326 ($13.26) | $1,508 ($1.51) | $4,662 ($0.466) |
| 4. A Mac Studio M5 Ultra in every family's home | $2,017 ($202) | $18,039 ($180) | $177,798 ($178) | $1,775,706 ($178) |

---

## 6. What to decide, and what to measure first

**Up to 100 presences, a hosted setup with the platform scaled to zero is the cheapest.**
- Open models per token are cheapest: on Vertex if leaving the EU is acceptable, on Mistral EU if not.
- Our own GPU scaled to zero costs about what today's stack costs.
- A box in each home costs ~$180 a presence a month, unless the family buys it.

**Scale the platform to zero now.** It saves $125–168 a month whatever else is decided (§1.2). The cost-optimization work started on 1 Dec.

**Test open-model quality before anything else.**
- **Cheapest test:** the grounding and safety packs on `donor-aina` with an open reply model, plus the Aina compile with an open memorizer. It costs cents in tokens, but it is a full eval round, so it needs your yes (eval spend is watched).
- **Routes into Kodama, today:**
  - OpenRouter through the existing `openai` provider (stateless Responses API; not tried).
  - Any machine running Ollama, through `ollama-local` (the pilot's route).
- **Missing:** a chat-completions provider in `backend/internal/model/provider`, for Mistral's endpoint, Vertex's open models and vLLM.
- The pilot's 4–8B models failed the memorizer. Nothing larger has been tried.

**What to promise about privacy depends on that test.**
- If the open models pass:
  - Run them on our own GPU scaled to zero, or on Mistral EU.
  - Move STT to an open model and TTS to an open model on a GPU of ours.
  - The promise becomes "no AI company reads a conversation" (own GPU), or "no US AI company" (Mistral EU).
- If they fail: pin today's providers to the EU (tier 1), drop Gemini Live, and move the gates off OpenAI. The promise becomes "processed in the EU, never used for training", and the bill stays about the same.

**Measure next:**

| What | Why | How |
|---|---|---|
| How fast a GPU wakes with the model loaded | Decides whether setup 3 can scale to zero | gpt-oss-120b on a Cloud Run RTX PRO 6000 in `europe-west4`, from cold to first token |
| Voice sessions one kodama-api instance carries | It is pinned to one instance; this is the first wall | A load test with `demo.e2e`'s scripted voice, adding sessions until first-audio latency degrades |
| A real 10–20 minute listener session | Every measured session was about one question. History growth and Live's re-billing are modelled, not measured | The guests on `guest-aina` (`20-slush-guests.md`), from the same counters |
| A hosted donor sitting | The building cost is assumed | The next donor interview on dev |
| The memorizer per session after the write guard | 43k–376k input tokens measured; the model uses 150k | The same counters, after a week of guest traffic |
| The bills | Every figure here is list price × measured usage. The ElevenLabs and LiveKit plans in use were not checked | The provider dashboards, once a month against this model |

---

## Sources

Read 1 Dec 2026 unless noted. Each price in [`inputs.yaml`](../research/cost-model/inputs.yaml) names its page.

- **Model APIs:** [Anthropic](https://platform.claude.com/docs/en/about-claude/pricing), [OpenAI](https://developers.openai.com/api/docs/pricing), [Vertex AI](https://cloud.google.com/vertex-ai/generative-ai/pricing), [Vertex open models](https://cloud.google.com/model-garden/partner-models/pricing), [Mistral](https://docs.mistral.ai/inference/pricing) and its [EU endpoint](https://docs.mistral.ai/inference/regional-inference), [OpenRouter](https://openrouter.ai/pricing) and its [Responses API](https://openrouter.ai/docs/api/reference/responses/overview).
- **Speech:** [ElevenLabs](https://elevenlabs.io/pricing/api), [Deepgram](https://deepgram.com/pricing), [Google Text-to-Speech](https://cloud.google.com/text-to-speech/pricing), [Google Speech-to-Text](https://cloud.google.com/speech-to-text/pricing).
- **Transport:** [LiveKit Cloud](https://livekit.com/pricing).
- **Google Cloud:** [Cloud Run, incl. GPUs](https://cloud.google.com/run/pricing) and [GPU regions](https://docs.cloud.google.com/run/docs/configuring/services/gpu), [Cloud SQL](https://cloud.google.com/sql/pricing), [load balancing and egress](https://cloud.google.com/vpc/network-pricing), [GPU machines](https://cloud.google.com/products/compute/pricing/accelerator-optimized), [e2-micro](https://gcloud-compute.com/e2-micro.html).
- **Data residency:** [Vertex](https://cloud.google.com/vertex-ai/generative-ai/docs/learn/data-residency), [ElevenLabs](https://elevenlabs.io/docs/overview/administration/data-residency), [LiveKit](https://docs.livekit.io/deploy/admin/regions/data-residency).
- **GPU rental:** [Hetzner](https://www.hetzner.com/dedicated-rootserver/matrix-gpu), [Nebius](https://nebius.com/prices), [Verda](https://verda.com/pricing).
- **Open models:** model cards on Hugging Face, including [gpt-oss-120b](https://huggingface.co/openai/gpt-oss-120b), [Qwen3.5-122B-A10B](https://huggingface.co/Qwen/Qwen3.5-122B-A10B) and [NVIDIA's cross-model τ² table](https://huggingface.co/nvidia/NVIDIA-Nemotron-3.5-Super-VL-120B-A12B-BF16).
- **Throughput:**
  - [gpt-oss-120b on one RTX PRO 6000](https://millstoneai.com/inference-benchmark/gpt-oss-120b-mxfp4-1x-rtx-pro-6000-blackwell)
  - [RTX PRO 6000 llama.cpp benchmarks](https://www.hardware-corner.net/gpu-llm-benchmarks/rtx-pro-6000-blackwell/)
  - [vLLM on RTX PRO 6000](https://www.databasemart.com/blog/vllm-gpu-benchmark-pro6000)
  - [two RTX 6000 cards](https://eordano.github.io/rtx-6000-research)
  - [llama.cpp on DGX Spark](https://github.com/ggml-org/llama.cpp/discussions/16578)
  - [Strix Halo LLM tests](https://community.frame.work/t/amd-strix-halo-ryzen-ai-max-395-gpu-llm-performance-tests/72521)
  - [gpt-oss-120b on M3 and M5 Ultra](https://elitetestengineering.substack.com/p/gpt-oss-120b-on-two-generations-of)
  - [M5 Max benchmarks](https://www.hardware-corner.net/m5-max-local-llm-benchmarks-20261233/)
- **Hardware prices:**
  - [Mac Studio (Apple Finland)](https://www.apple.com/fi/shop/buy-mac/mac-studio)
  - [ASUS GX10 (hinta.fi)](https://hinta.fi/5459477/asus-ascent-gx10-gx10-gg0003bn)
  - [Strix Halo 128 GB boxes (hinta.fi)](https://hinta.fi/haku?q=ryzen+ai+max%2B+395+128gb)
  - [RTX PRO 6000 Max-Q (Geizhals)](https://geizhals.de/nvidia-rtx-pro-6000-blackwell-max-q-workstation-edition-900-5g153-2200-000-a3563277.html)
  - [DGX Spark price change, Feb 2026](https://forums.developer.nvidia.com/t/2-23-2026-price-change-announcement/361713) and [Oct 2026](https://hwbusters.com/news/nvidia-dgx-spark-64gb-arrives-at-4999-as-the-128gb-model-jumps-to-6950/)
  - [DGX Station GB300 listing](https://www.tomshardware.com/desktops/nvidias-gb300-powered-dgx-station-desktop-tower-listed-for-nearly-usd100-000-online-enterprise-ai-powerhouse-now-available-to-buy-for-mere-mortals-with-lots-of-cash)
  - [Jetson AGX Thor vs DGX Spark](https://computingforgeeks.com/jetson-thor-vs-dgx-spark/)
- **Electricity in Finland:** [Sähkön hintatutka](https://sahkonhintatutka.fi/en/).
- **Usage:** Managed Prometheus on `kodama-500509`; queries in [`usage.md`](../research/cost-model/usage.md).
- **Local-model quality:** [`research/aina-pilot/REPORT.md`](../research/aina-pilot/REPORT.md).
