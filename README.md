# Kodama

An identity continuity service: a living AI guide that passes a person's knowledge and judgement on to the heirs they choose.

Someone tells Kodama about their life in spoken interviews. Kodama turns the recordings into a memory of linked pages. Later, a daughter or a successor can ask it questions out loud. It answers from what the person really said, and says so when they never spoke about something. It talks *about* the person, never *as* them.

**Status:** a working prototype with voice, two Flutter apps and an operator platform. It has never run as a public service. Every person in this repository's demos and tests is invented.

## What is worth reading here

| Question | How Kodama answers it | Start with |
|---|---|---|
| How do you keep an agent to its sources? | Each turn, the agent has to read a page, cite one, or say it does not know. A reply that does none of these goes to a second check, which replaces it if it states facts the pages do not support. | [`provenance/`](backend/internal/harness/provenance/), [`uncited_claim.go`](backend/internal/harness/uncited_claim.go) |
| How do you make a voice agent feel quick? | It starts answering on a copy of the conversation while two classifiers still decide whether the speaker has finished and is talking to it. A wrong guess is dropped and leaves no trace. | [`speculation.go`](backend/internal/harness/speculation.go), [`adk_fork.go`](backend/internal/harness/adk_fork.go), [`turn_gates.go`](backend/internal/harness/turn_gates.go) |
| How do you store a life so it can be searched? | Interviews are compiled into Markdown pages with links, revisions and named gaps, then searched by keyword and by meaning. The engine is a Go library that imports nothing else from Kodama. | [`backend/memorome/`](backend/memorome/), [data contract](docs/14-memorome.md) |
| How do you stop it giving dangerous advice? | Questions about medicine, law or money get a careful reply and a referral. A keyword check for crisis messages runs before any reply is spoken. Another check replaces replies that speak as the person. | [`guardrails/`](backend/internal/harness/guardrails/), [`classpack/`](backend/internal/harness/classpack/) |
| How do you know any of this works? | Test conversations run against the whole agent: 52 safety cases over 23 rules, and 13 on staying with the sources. | [`evals/packs/`](evals/packs/), run by [Circumstances](https://github.com/aenima-labs/circumstances) |

## How a reply is made

```mermaid
flowchart LR
    Speech[Listener speaks] --> Text[Transcribe]
    Text --> Gates["Is it for Kodama?<br/>Has the speaker finished?"]
    Text --> Draft["Draft a reply on a<br/>copy of the conversation"]
    Memory[(Memory pages)] --> Draft
    Gates -->|yes| Checks["Check sources<br/>and safety rules"]
    Draft --> Checks
    Checks --> Voice[Speak, sentence by sentence]
    Gates -->|no| Drop[Drop the draft]
```

The backend is one Go program built on Google's [Agent Development Kit](https://github.com/google/adk-go). LiveKit carries the audio, SQLite holds the memory index, and OpenTelemetry records each turn. Speech and language models are swappable, hosted or local. More in [the architecture](docs/03-architecture.md) and [how it thinks](docs/12-cognition.md).

## What we measured

- **Search.** Combining keyword and meaning search by rank was worse than meaning alone. Combining their scores instead put the right page first for 55 of 71 English questions, up from 39. The questions are machine-written and the memory has 28 pages. [Method and every rule tried](research/hybrid-fusion/README.md)
- **Recall timing.** Should a voice agent wait for a slow memory search, or answer with what it already has? [Stale but on Time](https://github.com/aenima-labs/science/tree/main/experiments/stale-but-on-time) is our draft paper on that, with data and code.
- **Latency.** [Where the time goes in a reply](docs/09-latency.md), measured on the hosted version.

## Known limits

- Pass rates for the safety and grounding cases are not published yet.
- The source check judges a reply as a whole. After citing one page, the agent can still add a fact that page does not contain ([#177](https://github.com/aenima-labs/kodama/issues/177)).
- It is built for a few presences: one backend instance with SQLite. It has not been tested under load.
- Kodama is not a therapist or a treatment for grief.

## Finding your way

| Path | What is there |
|---|---|
| [`backend/`](backend/) | The Go backend: voice agent, API, memory engine, operator command line |
| [`apps/`](apps/), [`packages/`](packages/) | Flutter apps for the person telling the story and the person listening, and their shared code |
| [`platform/`](platform/) | Web app for operators: settings, traces, test runs |
| [`evals/`](evals/) | Test cases and the Circumstances plugin |
| [`data/memorome-starter/`](data/memorome-starter/) | Sample memories you can read as plain Markdown |
| [`research/`](research/) | Experiments and the papers behind the design |
| [`infra/`](infra/), [`config/`](config/), [`tasks/`](tasks/) | Docker, Terraform, configuration and `uv run inv` tasks |
| [`docs/`](docs/) | Design documents: start with the [overview](docs/00-overview.md) and the [glossary](docs/13-glossary.md) |

To run the tests of the memory engine and the agent, you need Go, a C compiler and libopus:

```bash
cd backend && go test -tags sqlite_fts5 -short ./memorome/... ./internal/harness/...
```

Hosting, the full laptop stack, evals and iOS releases are covered in [running and operating Kodama](docs/23-operations.md). Open work is in the [issues](https://github.com/aenima-labs/kodama/issues). To contribute, read [CONTRIBUTING.md](CONTRIBUTING.md); to report a vulnerability, [SECURITY.md](SECURITY.md).

## License

[Apache License 2.0](LICENSE). The Cinzel font in [`assets/brand/fonts/`](assets/brand/fonts/) is under the SIL Open Font License ([`OFL.txt`](assets/brand/fonts/OFL.txt)).
