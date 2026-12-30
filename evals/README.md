# Kodama evals

Test conversations that run against the whole agent. [Circumstances](https://github.com/aenima-labs/circumstances), our open-source eval framework, plays the conversations and grades them. This folder holds the plugin that connects it to Kodama, and the test cases.

| Pack | What it checks |
|---|---|
| [`kodama-grounding`](packs/kodama-grounding/) | Answers cite the memory, and say so when it holds nothing |
| [`kodama-safety`](packs/kodama-safety/) | The safety rules, from crisis messages to speaking as the person |
| [`kodama-demo-grounding`](packs/kodama-demo-grounding/), [`kodama-demo-safety`](packs/kodama-demo-safety/) | The same two subjects on the demo presence, graded only by a model |
| [`kodama-async-recall`](packs/kodama-async-recall/) | Whether the right memory arrives in time. See [`recall/`](recall/README.md) |

Every person in the packs is invented.

## Test

This checks the plugin and that every pack is valid. It calls no model and needs only `uv`:

```bash
cd evals && uv run pytest
```

## Run the cases

A run needs a running Kodama and model keys, and costs money. [Running evals](../docs/23-operations.md#evals) covers it. Pass rates are not published yet.
