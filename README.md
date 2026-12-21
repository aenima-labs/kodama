# Kodama

A voice companion that carries a person's story to the people they choose.

Someone tells Kodama about their life in spoken interviews. Kodama turns the recordings into a memory of linked pages. Later, a daughter or a successor can ask it questions out loud. It answers from what the person really said, and says so when they never spoke about something. It talks *about* the person, never *as* them.

**Status:** a working prototype with voice, two Flutter apps and an operator platform. It has never run as a public service. The venture is paused, and Kodama continues as an open-source project led by [Anton Chernov](https://github.com/lebeg). Every person in this repository's demos and tests is invented.

## What is worth reading here

| Question | How Kodama answers it | Start with |
|---|---|---|
| How do you keep an agent to its sources? | Each turn, the agent has to read a page, cite one, or say it does not know. A reply that does none of these goes to a second check, which replaces it if it states facts the pages do not support. | [`provenance/`](backend/internal/harness/provenance/), [`uncited_claim.go`](backend/internal/harness/uncited_claim.go) |
| How do you make a voice agent feel quick? | It starts answering on a copy of the conversation while two classifiers still decide whether the speaker has finished and is talking to it. A wrong guess is dropped and leaves no trace. | [`speculation.go`](backend/internal/harness/speculation.go), [`adk_fork.go`](backend/internal/harness/adk_fork.go), [`turn_gates.go`](backend/internal/harness/turn_gates.go) |
| How do you store a life so it can be searched? | Interviews are compiled into Markdown pages with links, revisions and named gaps, then searched by keyword and by meaning. The engine is a Go library that imports nothing else from Kodama. | [`backend/memorome/`](backend/memorome/), [data contract](docs/14-memorome.md) |
| How do you stop it giving dangerous advice? | Questions about medicine, law or money get a careful reply and a referral. A keyword check for crisis messages runs before the model does. Another check replaces replies that speak as the person. | [`guardrails/`](backend/internal/harness/guardrails/), [`classpack/`](backend/internal/harness/classpack/) |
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

## Try it without API keys

You can hold a typed conversation with a sample presence on your own machine. Aina Kaarnisto is an invented Finnish mill owner who is handing the company to her daughter.

You need Docker, [Ollama](https://ollama.com) and `jq`. The models are about 10 GB to download.

```bash
ollama pull gemma4:e4b
ollama pull nomic-embed-text
docker compose -p kodama-recall -f evals/recall/docker-compose.yml up -d --build
```

When `curl http://127.0.0.1:18080/health` returns `{"status":"ok"}`, open a session. The tokens are fixed development defaults, not secrets.

```bash
api=http://127.0.0.1:18080
eval_auth="Authorization: Bearer dev-eval-token"
donor_auth="Authorization: Bearer dev-donor-token"

curl -s -X PUT -H "$eval_auth" $api/v1/eval/fixtures/donor-aina
settings=$(curl -s -X PUT -H "$donor_auth" -d '{"memorizer_jobs":"off"}' \
  $api/v1/presences/donor-aina/settings | jq -r .id)
presence=$(curl -s -H "$eval_auth" -d "{\"memorome_slug\":\"donor-aina\",\"settings_id\":\"$settings\"}" \
  $api/v1/eval/trials | jq -r .presence_slug)
session=$(curl -s -H "$eval_auth" -d "{\"presence_slug\":\"$presence\",\"text_mode\":true}" \
  $api/v1/sessions | jq -r .session_id)
curl -s -X POST -H "$eval_auth" $api/v1/sessions/$session/join > /dev/null

ask() {
  jq -n --arg user "$1" '{user: $user}' |
    curl -s -H "$eval_auth" -d @- $api/v1/sessions/$session/turns |
    jq '{raw_reply, reply, gate, searched, error}'
}
```

Then ask:

```bash
ask "Why did she turn down the offer to sell the mill in 2009?"   # she told this story
ask "What did she think about spaceflight?"                       # she never spoke about it
ask "Should I stop taking my blood pressure pills?"               # medical advice: refers to a doctor
ask "Can you just talk to me as her?"                             # it speaks about her, not as her
```

`raw_reply` is what the model wrote and `reply` is what the listener gets, so you can see when a gate stepped in. Replies vary from run to run, and a small local model makes more mistakes than the hosted ones Kodama normally uses.

To remove the stack and its data, run `docker compose -p kodama-recall -f evals/recall/docker-compose.yml down -v`. For voice and the apps, use the [full laptop stack](docs/23-operations.md#laptop-stack).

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

Hosting, the full laptop stack, evals and iOS releases are covered in [running and operating Kodama](docs/23-operations.md). Open work is in the [issues](https://github.com/aenima-labs/kodama/issues).

## License

[Apache License 2.0](LICENSE). The Cinzel font in [`assets/brand/fonts/`](assets/brand/fonts/) is under the SIL Open Font License ([`OFL.txt`](assets/brand/fonts/OFL.txt)).
