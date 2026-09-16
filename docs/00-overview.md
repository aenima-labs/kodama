# Kodama — Overview

> **Status:** Active
> **Last updated:** 2026-09-15

---

## What this is

Kodama is a voice-first companion that knows a person's stories and speaks about them to the people who come after. The `kodama` repo is a working voice loop with two Flutter apps, a Go harness on `adk-go` v2, a markdown memorome indexed in SQLite, and a Cloud Run deployment used by TestFlight builds. Vocabulary: [`docs/13-glossary.md`](13-glossary.md).

**Laptop-stack success criterion:** a listener on macOS asks a question whose answer is in the Elias starter memorome and hears a grounded, cited reply. A donor on macOS is greeted from the onboarding graph, not a blank interviewer.

**GCP-dev success criterion:** the same loop against `https://dev.api.kodama.house` after `inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house`. Arnold (empty `POST /v1/presences` scaffold) is not the eval fixture.

Local-first is not "no cloud." GCP-dev and TestFlight exist. The laptop stack is the inner loop; GCP-dev is the outer one. `inv donor.run --hosted` is a laptop **client** against GCP-dev, not a local stack.

Cognition design (fast path, backthoughts, memorizer): [`docs/12-cognition.md`](12-cognition.md). Memorome data contract (associations, revisions, voids): [`docs/14-memorome.md`](14-memorome.md). Honest working/not-working split: [`docs/06-mvp-scope.md`](06-mvp-scope.md).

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

Do not run `corpus.seed` — it is a deprecated no-op. Do not run `mobile.run` — use `donor.run` / `listener.run`.

---

## Docs map

| Doc | What it is |
|-----|------------|
| [03-architecture.md](03-architecture.md) | Running architecture; component map [img/kodama-components.svg](img/kodama-components.svg) (`inv docs.architecture`) |
| [02-product-surfaces.md](02-product-surfaces.md) | Listener, donor, and the operator platform surfaces |
| [04-stack.md](04-stack.md) | Concrete tool choices |
| [06-mvp-scope.md](06-mvp-scope.md) | What works, what doesn't, smoke test |
| [13-glossary.md](13-glossary.md) | Canonical terms (memorome, presence, donor, listener, association, void) |
| [12-cognition.md](12-cognition.md) | Fast path / backthoughts / memorizer |
| [14-memorome.md](14-memorome.md) | Memorome data contract: links, cues, revisions, voids |
| [11-worklog.md](11-worklog.md) | Active workstreams against the roadmap |
| [10-gcp-setup.md](10-gcp-setup.md) | Cloud Run + Litestream |
| [archive/](archive/) | Historical v1 cloud architecture |
