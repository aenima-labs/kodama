# Kodama — Overview

> **Status:** Active
> **Last updated:** 2026-12-01

---

## What this is

Kodama is a voice-first companion that knows a person's stories and speaks about them to the people who come after. The `kodama` repo is a working voice loop with two Flutter apps (also served as web apps), an operator platform, a Go harness on `adk-go` v2, a markdown memorome indexed in SQLite, and a Cloud Run deployment (hosted dev) used by the web apps and TestFlight builds. Vocabulary: [`docs/13-glossary.md`](13-glossary.md).

These docs say how Kodama works now. What is being built, what is planned and what is still to decide are issues on the [Ænima Labs board](https://github.com/orgs/aenima-labs/projects/1), not pages here.

Local-first is not "no cloud." GCP-dev and TestFlight exist. The laptop stack is the inner loop; GCP-dev is the outer one. `inv donor.run --hosted` is a laptop **client** against GCP-dev, not a local stack.

Cognition design (fast path, backthoughts, memorizer): [`docs/12-cognition.md`](12-cognition.md). Memorome data contract (associations, revisions, voids): [`docs/14-memorome.md`](14-memorome.md).

---

## Why local-first still matters

1. **Fastest path to a real conversation.** The product question ("does this feel meaningful?") is answerable on a laptop.
2. **Model experimentation is cheaper.** Gemma 4 runs on Apple Silicon via Ollama. Swapping models is a config change; cloud providers are the same `LlmClient` interface.
3. **The interfaces are identical.** Every `SttClient`, `LlmClient`, `TtsClient`, and data-store call goes through pluggable Go interfaces. GCP dev already swaps several of them.

Local-first is not "no cloud." GCP-dev and TestFlight exist. The laptop stack is the inner loop; GCP-dev is the outer one.

---

## System diagram

```mermaid
flowchart LR
    Donor[Flutter donor]
    Listener[Flutter listener]
    subgraph Docker [docker-compose: 3 services]
        LK[LiveKit SFU]
        Kodama[cmd/kodama\nAPI + agent + pipeline\nembedded NATS + SQLite]
        Audio[audio sidecar\nWhisper + Piper]
    end
    Ollama["Ollama on Mac host"]

    Donor -->|"WebRTC audio"| LK
    Listener -->|"WebRTC audio"| LK
    Donor -->|"REST"| Kodama
    Listener -->|"REST"| Kodama
    LK <--> Kodama
    Kodama --> Audio
    Kodama --> Ollama
```

**Ollama runs on the Mac host** (not in docker) so it has Metal. Containers reach it at `http://host.docker.internal:11434`. Cloud Run does not use Ollama; see [`docs/10-gcp-setup.md`](10-gcp-setup.md).

---

## Quick start

```bash
# 1. Pull the LLM (runs on Mac GPU)
uv run inv llm.pull --model=gemma4:e4b
uv run inv llm.pull --model=nomic-embed-text

# 2. Copy secrets template
cp config/secrets.example.yaml config/secrets.yaml

# 3. Start everything
uv run inv dev.up

# 4. Bootstrap the Elias starter memorome
uv run inv memorome.bootstrap --donor=donor-elias

# 5. Launch apps
uv run inv listener.run --device=macos
uv run inv donor.run --device=macos
```

Then check the loop:

- **Listener:** start a session against Elias, hold the mic, and ask where Elias worked. Expect a spoken answer grounded in the railway page, with `cite` (no invented facts). Ask what Elias thought about spaceflight: it should abstain.
- **Donor:** start a session; Kodama greets from the onboarding graph (introduction), not from a blank interviewer prompt.
- `curl http://localhost:8080/health` returns `{"status":"ok"}`.

The same check against hosted dev is in [`10-gcp-setup.md`](10-gcp-setup.md) "Smoke test". New presences made in the donor app (`POST /v1/presences`) start from an empty memorome scaffold; they do not load a starter. `uv run inv dev.reset` wipes the laptop stack's SQLite and NATS volumes.

Do not run `corpus.seed` or `corpus.wipe`: they are deprecated no-ops. Do not run `mobile.run`: use `donor.run` / `listener.run`.

---

## Docs map

| Doc | What it is |
|-----|------------|
| [01-references.md](01-references.md) | Prior art |
| [02-product-surfaces.md](02-product-surfaces.md) | Listener, donor, and the operator platform surfaces |
| [03-architecture.md](03-architecture.md) | Running architecture; component map [img/kodama-components.svg](img/kodama-components.svg) (`inv docs.architecture`) |
| [04-stack.md](04-stack.md) | Concrete tool choices |
| [09-latency.md](09-latency.md) | Where the time goes in a reply, and how it is measured |
| [10-gcp-setup.md](10-gcp-setup.md) | Hosted dev on Cloud Run + Litestream; hosted smoke test |
| [12-cognition.md](12-cognition.md) | Fast path / backthoughts / memorizer |
| [13-glossary.md](13-glossary.md) | Canonical terms (memorome, presence, donor, listener, association, void) |
| [14-memorome.md](14-memorome.md) | Memorome data contract: links, cues, revisions, voids |
| [15-logotype.md](15-logotype.md) | The logotype |
| [16-demo.md](16-demo.md) | Aina Kaarnisto, the synthetic demo presence, and what the showcase packs test |
| [19-ios-apple-team.md](19-ios-apple-team.md) | iOS signing: Apple team, bundle IDs, certificates, releases |
| [21-gemini-live.md](21-gemini-live.md) | The Gemini Live voice engine |
| [22-cascade-voice-track.md](22-cascade-voice-track.md) | The cascade on the Opus voice track |
| [23-operations.md](23-operations.md) | Running and operating Kodama: hosted dev, laptop stack, evals, iOS apps, tasks |
| [api/](api/) | OpenAPI, data channel messages, tool schemas |
| [reference/](reference/) | L0 guardrail, L1 and L2 source specs; old and new commit ids from the history rewrite of 21 December 2026 |
| [archive/](archive/) | Historical: v1 cloud architecture, the final demo's run of show, the Slush 2026 docs |
