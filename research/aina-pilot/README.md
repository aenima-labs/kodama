# Aina local-model pilot

Question: can a local model generate and compile Aina's memories with acceptable quality and in acceptable time?
Answer and numbers: [REPORT.md](REPORT.md).

- `cards/` — ten episode cards, 81 facts with ids. E04 and E10 retell starter episodes.
- `sittings/` — the kept sittings; `attempts/` every try; `checks.jsonl` the automatic check; `review.yaml` the reading.
- `baseline/` — the 87-fact reference list and the reading notes.
- `runs/` — compiled memoromes and `runs.jsonl` (one line per pass); `dropped.json` the tool calls Ollama threw away.
  `sittings-gemma4/snapshots/NN` is `compiled/` after sitting NN; it is not on `main` (ignored there), and the
  eleven copies of the pilot run are in commit `9423b2e` (`claude/aina-local-pilot-020c99`).
- `measurements.md`, `judgement.yaml` — all passes, and the facts per card.
- `scripts/` — run from the repo root with `uv run python`, e.g. `compile_run.sh`, `make_sittings.sh`, `compile_sittings.sh`.
