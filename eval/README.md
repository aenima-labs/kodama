# Kodama Eval Harness

Offline evaluation harness for the retrieval pipeline and model paths.

## Setup

```bash
cd eval
python3 -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
```

## Run

```bash
# Run all metrics against the synthetic corpus
python -m pytest tests/ -v

# Evaluate a specific model path
python runners/cascade_a.py --corpus corpus/synthetic.json --out results/cascade_a.json
```

## Metrics

- `recall_at_k` — retrieval quality (dense + BM25 + cross-modal)
- `citation_accuracy` — fraction of citations that point to evidence actually supporting the claim
- `abstention_precision` — when the corpus is silent, does the agent abstain?
- `ttfa_ms` — simulated time-to-first-audio (prompt assembly + LLM TTFT + TTS TTFA)
- `wer_per_language` — per-language Word Error Rate for the STT path
- `mos_per_language` — per-language Mean Opinion Score for TTS (human eval placeholder)
