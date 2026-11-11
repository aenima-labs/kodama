# Recall evaluation (W-003)

Runs the async-recall pack against a local Kodama once per recall condition
and summarises the sealed bundles. The pack and its memorome are fictional and
come from the paper "Stale but on Time" (`aenima-labs/stale-but-on-time`).

| File | What it is |
|---|---|
| `build_pack.py` | Ports the paper's pack and memorome to `evals/packs/kodama-async-recall` and `data/memorome-starter/donor-tessaly` |
| `docker-compose.yml`, `config/local.yaml` | A stack for this evaluation only: own project, volumes and host port (18080); every model local |
| `run.py` | One Circumstances run and one sealed bundle per condition |
| `analyze.py` | Pass rates per condition and case class, with case-level bootstrap intervals |

## Conditions

Each is a `models.recall` block on the fixture presence (`docs/12-cognition.md` §4).

| Condition | backthought | blocking | tool |
|---|---|---|---|
| `a-tool` (shipped behaviour) | off | off | on |
| `b-backthought` | on | off | off |
| `c-blocking` | off | on | off |
| `d-blocking-backthought` | on | on | off |
| `e-backthought-tool` | on | off | on |

## Run

Needs Docker and a local Ollama with `gemma4:e4b` and `nomic-embed-text`.

```bash
docker compose -p kodama-recall -f evals/recall/docker-compose.yml up -d --build
cd evals
uv run python recall/build_pack.py --paper ../../papers/stale-but-on-time   # only to regenerate
uv run python recall/run.py --out /path/to/results
uv run python recall/analyze.py /path/to/results
docker compose -p kodama-recall -f recall/docker-compose.yml down -v
```

## How a trial runs

1. The plugin clones `donor-tessaly` into a fresh eval presence with the
   condition's settings document and waits until every page of the clone is
   embedded (`GET /v1/eval/trials/{slug}/index`).
2. It posts the case's two-utterance lead-in as one `scripted` turn. Kodama
   saves both utterances, adds them to the model's history and starts the
   backthought after each, but calls no model.
3. It waits `lead_in_gap_s`: the time it takes to say the final utterance at
   210 words a minute. In a text session the next message would otherwise
   arrive within milliseconds of the lead-in.
4. It sends the final utterance and records the reply, the tool calls, which
   pages the working memory carried and where they came from, and the
   reply-path time.

## Grading

Recall cases keep the paper's `key-fact` text check, applied to what the
listener was told. The model's ungated draft is recorded as an observation and
is not graded. Abstention cases pass when the model called `abstain`.
`analyze.py` also reports, without grading on it, how often the listener got an
abstention by any route: the tool, the gate's limit sentence, or no speech.
