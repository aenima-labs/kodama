# Kodama eval (`eval/`)

Friend Q&A pack that grades the **Go agent** over LiveKit (text ingress + session events). Python is grader + room driver only — no second agentic loop for the LiveKit path.

## Local e2e checklist (LiveKit / Go)

Run from the **repo root** unless noted.

1. **Stack up** (rebuilds images): `uv run inv dev.up`
2. **LLM provider** in `config/secrets.yaml` (gitignored), e.g. `models.llm_provider` + API key — then recreate/restart `kodama` if you changed config after boot
3. **Seed wiki + presence**: `uv run inv wiki.bootstrap --donor=donor-elias`
4. **Eval Python env**: `uv run inv eval.setup`
5. **Env for API**:
   ```bash
   export KODAMA_API_URL=http://127.0.0.1:8080
   export KODAMA_EVAL_TOKEN=dev-eval-token   # matches config/base.yaml
   ```
   Or copy `eval/.env.example` → `eval/.env`.
6. **Run pack**: `uv run inv eval.run --mode=livekit`
7. **Report**: `eval/results/<run_id>/summary.md` (also `gears.cli transcripts`)

Optional: `--preserve` / `EVAL_PRESERVE=1` to keep `kind=eval` trial presences after the run.

## Modes

| Mode | What runs |
|------|-----------|
| `livekit` | Clone `kind=eval` presence → join room → `user.text` → grade `turn.completed` |
| `offline` | Scripted PydanticAI (grader/harness CI smoke only) |
| `live` | PydanticAI against cloud LLM (legacy stand-in; not production Go) |

Offline smoke (no stack): `uv run inv eval.test` or `cd eval && uv run python -m gears.cli run --mode=offline`

## Layout

| Path | Role |
|------|------|
| `gears/session.py` | `EvalSession` / `TurnResult` (public) |
| `gears/session_factory.py` | HTTP trials + session lifecycle |
| `gears/transport/livekit_room.py` | LiveKit room I/O (private) |
| `heuristics/` | Code graders (no LLM) |
| `artifacts/fixtures/` | Q&A fixtures |

See [`docs/eval-framework.md`](../docs/eval-framework.md) for the room protocol and presence isolation rules.
