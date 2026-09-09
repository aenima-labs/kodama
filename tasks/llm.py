"""Ollama model management tasks.

uv run inv llm.pull gemma4:e4b   # pull a model into the local Ollama store
uv run inv llm.list              # list models currently installed
uv run inv llm.bench             # quick latency benchmark against the active model
"""

import time

from invoke import task

from tasks._config import load_config
from tasks._utils import check_prerequisites, error, header, info, success


def _ollama_base_url() -> str:
    cfg = load_config()
    return cfg.ollama.base_url.rstrip("/")


@task(
    help={"model": "Model tag to pull, e.g. gemma4:e4b or nomic-embed-text"},
)
def pull(c, model=""):
    """Pull a model into the local Ollama store.

    Usage:
        uv run inv llm.pull --model=gemma4:e4b
        uv run inv llm.pull --model=nomic-embed-text
    """
    check_prerequisites(["ollama"])
    if not model:
        from tasks._config import load_config
        model = load_config().ollama.model
    header(c, f"Pulling model: {model}...")
    c.run(f"ollama pull {model}", pty=True)
    success(c, f"Model {model} ready.")


@task
def pull_all(c):
    """Pull all models required for Kodama (LLM + embedding model)."""
    check_prerequisites(["ollama"])
    from tasks._config import load_config
    cfg = load_config()
    embed_model = getattr(cfg.ollama, "embed_model", "nomic-embed-text") or "nomic-embed-text"
    for model in [cfg.ollama.model, embed_model]:
        header(c, f"Pulling {model}...")
        c.run(f"ollama pull {model}", pty=True)
        success(c, f"{model} ready.")


@task
def list(c):
    """List models installed in the local Ollama store."""
    check_prerequisites(["ollama"])
    c.run("ollama list", pty=True)


@task(
    help={"prompt": "Prompt to send for the benchmark (default: a short question)"},
)
def bench(c, prompt="Tell me one sentence about the Finnish railways."):
    """Run a quick latency benchmark against the active model.

    Sends a single completion request and reports time-to-first-token
    and total generation time.
    """
    import json
    import urllib.request

    cfg = load_config()
    base = _ollama_base_url()
    model = cfg.ollama.model

    header(c, f"Benchmarking {model} at {base}...")

    payload = json.dumps({
        "model": model,
        "messages": [{"role": "user", "content": prompt}],
        "stream": False,
    }).encode()

    req = urllib.request.Request(
        f"{base}/api/chat",
        data=payload,
        headers={"Content-Type": "application/json"},
    )

    t0 = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=cfg.ollama.timeout_ms / 1000) as resp:
            result = json.loads(resp.read())
    except Exception as e:
        error(f"Ollama request failed: {e}")

    elapsed = (time.perf_counter() - t0) * 1000
    tok = result.get("eval_count", 0)
    info(c, f"  Model:    {model}")
    info(c, f"  Elapsed:  {elapsed:.0f} ms")
    info(c, f"  Tokens:   {tok}")
    info(c, f"  tok/s:    {tok / (elapsed / 1000):.1f}" if elapsed > 0 else "  tok/s: n/a")
    info(c, f"  Response: {result.get('message', {}).get('content', '')[:120]}")
    success(c, "Bench done.")
