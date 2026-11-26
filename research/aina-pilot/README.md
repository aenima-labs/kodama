# Aina local-model pilot — unfinished (stopped 26 Nov 2026, usage limit)

Question: can a local model generate and compile Aina's memories with acceptable quality and in acceptable time?
No verdict yet. What exists:

- `cards/` — ten episode cards, 82 facts with ids and check expressions. E04 and E10 retell starter episodes.
- `baseline/reference_facts.yaml` — 87 facts of the starter's raw material; the hosted-compiled starter keeps 86.
- `scripts/` — `compile_run.sh` (memorizer over files into `runs/NAME/`), `gen_sitting.py`, `check_sitting.py`,
  `make_sittings.sh`, `check_pages.py` (pages by folder, frontmatter), `check_facts.py`, `report_runs.py`.
- `runs/probe-*` — the first starter transcript (482 words) compiled once per model and thinking mode.

Probe results, one transcript each, Ollama 0.40.16, context 32,768 (Ollama's default here; no prompt was cut):

| run | result |
|---|---|
| gemma4:e4b, thinking off | 65 s, 11 model calls, largest prompt 8,024 tokens, 6 pages with real bodies; no void page, no links, one invented claim (Elias "co-founder") |
| gemma4:e4b, thinking on (Kodama's default) | twice no pages: once 92 s with no tool call, once the 120 s call timeout |
| qwen3:8b, thinking off | 73 s, 3 calls, 8 pages with frontmatter and empty bodies |
| qwen3:8b, thinking on | 187 s, 4 calls, 9 thin pages (about 60 words each), found the deferred void |

Not done: the full baseline (step 3), the ten sittings (step 4; one trial sitting kept 9 of 9 facts but was
1,507 words, so `gen_sitting.py` needs more, smaller parts), compiling them (step 5), judging (step 6), the report.

Gaps met so far: Kodama could not set Ollama's context length or thinking (added as `ollama.num_ctx`,
`ollama.think`); `config/local.yaml` uses OpenAI embeddings, so a local compile must force `--embed local`;
Ollama sees about 10 GiB free beside the Docker VM and evicts one model to load another, so do not mix models in one run.
