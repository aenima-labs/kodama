"""Model calls, tokens and cost per trial of a recall run on hosted models.

Reads the span dumps run.py saves beside the bundles
(``<root>/telemetry/<condition>.kodama-traces.jsonl``, one line per trial)
and the trial table of analyze.py (``<root>/trials.csv``, for the reply-path
time and the blocking-recall wait), and writes ``<root>/telemetry.csv`` (one
row per trial) and ``<root>/cost.json`` (prices used, totals per condition
and for the run).

Every request to OpenAI is one ``openai.responses`` span. A span that carries
request fields (``kodama.openai.reasoning_effort``) is an output check
(classifier); the reply's own calls send none. A span with no usage is an
unmetered call: the greeting and advice checks stream their response
(``kodama.openai.stream``), the HTTP capture records no usage for a streamed
response, and since Kodama 53f6e2f these checks may stop reading the stream
once their verdict is decided. What OpenAI bills for an unmetered call is not
known here, so ``cost_usd`` counts calls with usage only and
``cost_usd_upper`` adds each unmetered call as if it had been billed in full:
the largest input of any metered call of the same provider and role in the
run, uncached, plus its ``max_output_tokens``.

Kodama has no HTTP span for Anthropic. A reply call to a Claude model is the
ADK ``generate_content <model>`` span, whose usage comes from the Messages
response: ``gen_ai.usage.input_tokens`` is Anthropic's uncached input and
``gen_ai.usage.cache_read.input_tokens`` the cache reads, so input here is
their sum, as for OpenAI. Kodama sets no cache breakpoints, so there are no
cache writes to price. A Claude span without usage is counted as unmetered,
with the largest metered Claude reply input of the run plus its max_tokens as
the upper bound. The ``generate_content`` spans of OpenAI models are skipped: their
``openai.responses`` child is the same call.

Embeddings are not in the turn spans. ``cost.json`` estimates them from the
characters of the fixture memorome (embedded once per trial, when the trial's
presence is cloned) plus twice the characters of the case's user lines (a
generous allowance for query embeddings), at four characters per token. The
memorome is nearly all of it.

  cd evals && uv run python recall/telemetry_cost.py <root>
"""

from __future__ import annotations

import argparse
import csv
import json
from collections import defaultdict
from pathlib import Path

import yaml

EVALS = Path(__file__).resolve().parents[1]
REPO = EVALS.parent
MEMOROME = REPO / "data" / "memorome-starter" / "donor-tessaly"
PACK = EVALS / "packs" / "kodama-async-recall"

# USD per million tokens, as in pricing/prices.yaml of the paper repository.
# OpenAI: https://developers.openai.com/api/docs/pricing (standard tier, short
# context); Anthropic: https://platform.claude.com/docs/en/about-claude/pricing.
# Both read on 2026-11-13.
PRICES = {
    "gpt-5.6-luna": {"input": 0.20, "cached_input": 0.02, "output": 1.20},
    "text-embedding-3-small": {"input": 0.02, "cached_input": 0.02, "output": 0.0},
    "claude-sonnet-5": {"input": 2.00, "cached_input": 0.20, "output": 10.00},
    # Local models through the host's Ollama: no API cost.
    "gemma4:e4b": {"input": 0.0, "cached_input": 0.0, "output": 0.0},
    "nomic-embed-text": {"input": 0.0, "cached_input": 0.0, "output": 0.0},
}
PRICE_SOURCE = {
    "openai": "https://developers.openai.com/api/docs/pricing (standard tier), read 2026-11-13",
    "anthropic": "https://platform.claude.com/docs/en/about-claude/pricing, read 2026-11-13",
}
PROVIDERS = ("openai", "anthropic")
# A run on a local model adds a "local" provider (its columns appear only then,
# so a hosted run's outputs are unchanged).
LOCAL_SOURCE = "the host's Ollama; no API cost"
LOCAL_MODELS = ("gemma4:e4b", "nomic-embed-text")
CHARS_PER_TOKEN = 4


def price(model: str) -> dict[str, float]:
    for name, entry in PRICES.items():
        if model == name or model.startswith(name + "-"):
            return entry
    raise SystemExit(f"no price for model {model!r}")


def usd(model: str, uncached: int, cached: int, output: int) -> float:
    p = price(model)
    return (
        uncached * p["input"] + cached * p["cached_input"] + output * p["output"]
    ) / 1e6


# What the Anthropic adapter of Kodama 70dcabb sends for a realtime slot that
# names only provider and model (internal/model/adapt/anthropic.go): it is not
# on any span, so the run records it from the code.
ANTHROPIC_MAX_TOKENS = 4096


def is_local(span: dict) -> bool:
    model = span["attributes"].get("gen_ai.request.model", "")
    return span["name"].startswith("generate_content") and model.startswith("gemma")


def is_claude(span: dict) -> bool:
    a = span["attributes"]
    model = a.get("gen_ai.request.model", "")
    return span["name"].startswith("generate_content") and (
        a.get("gen_ai.provider.name") == "anthropic" or model.startswith("claude")
    )


def calls(record: dict) -> list[dict]:
    out = []
    for trace in record["traces"]:
        for span in trace["spans"]:
            a = span["attributes"]
            ms = (span["end_unix_nano"] - span["start_unix_nano"]) / 1e6
            if span["name"] == "openai.responses":
                out.append(
                    {
                        "provider": "openai",
                        "role": "check"
                        if "kodama.openai.reasoning_effort" in a
                        else "reply",
                        "model": a.get("gen_ai.response.model")
                        or a.get("gen_ai.request.model", ""),
                        "used": "gen_ai.usage.input_tokens" in a,
                        "input": int(a.get("gen_ai.usage.input_tokens", 0)),
                        "cached": int(a.get("kodama.openai.usage.cached_tokens", 0)),
                        "output": int(a.get("gen_ai.usage.output_tokens", 0)),
                        "reasoning": int(
                            a.get("kodama.openai.usage.reasoning_tokens", 0)
                        ),
                        "max_output": int(a.get("kodama.openai.max_output_tokens", 0)),
                        "effort": a.get("kodama.openai.reasoning_effort"),
                        "temperature": a.get("gen_ai.request.temperature"),
                        "ms": ms,
                    }
                )
            elif is_claude(span):
                cached = int(a.get("gen_ai.usage.cache_read.input_tokens", 0))
                out.append(
                    {
                        "provider": "anthropic",
                        "role": "reply",
                        "model": a.get("gen_ai.request.model", ""),
                        "used": "gen_ai.usage.input_tokens" in a,
                        "input": int(a.get("gen_ai.usage.input_tokens", 0)) + cached,
                        "cached": cached,
                        "output": int(a.get("gen_ai.usage.output_tokens", 0)),
                        "reasoning": int(
                            a.get("gen_ai.usage.reasoning.output_tokens", 0)
                        ),
                        "max_output": ANTHROPIC_MAX_TOKENS,
                        "effort": None,
                        "temperature": a.get("gen_ai.request.temperature"),
                        "ms": ms,
                    }
                )
            elif is_local(span):
                # The local reply. The local output checks leave no model span,
                # so they are not counted here.
                out.append(
                    {
                        "provider": "local",
                        "role": "reply",
                        "model": a.get("gen_ai.request.model", ""),
                        "used": "gen_ai.usage.input_tokens" in a,
                        "input": int(a.get("gen_ai.usage.input_tokens", 0)),
                        "cached": int(a.get("gen_ai.usage.cache_read.input_tokens", 0)),
                        "output": int(a.get("gen_ai.usage.output_tokens", 0)),
                        "reasoning": int(
                            a.get("gen_ai.usage.reasoning.output_tokens", 0)
                        ),
                        "max_output": 0,
                        "effort": None,
                        "temperature": a.get("gen_ai.request.temperature"),
                        "ms": ms,
                    }
                )
    return out


def chars(paths: list[Path]) -> int:
    return sum(len(p.read_text()) for p in paths)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("root")
    parser.add_argument(
        "--embed-model",
        default="text-embedding-3-small",
        help="the embedding model of the run (nomic-embed-text for a local run: no cost)",
    )
    args = parser.parse_args()
    root = Path(args.root)

    with open(root / "trials.csv", newline="") as f:
        trials = {
            (r["condition"], r["case"], int(r["attempt"])): r for r in csv.DictReader(f)
        }
    records: list[tuple[str, dict, list[dict]]] = []
    for path in sorted((root / "telemetry").glob("*.kodama-traces.jsonl")):
        condition = path.name.split(".")[0]
        for line in path.read_text().splitlines():
            record = json.loads(line)
            records.append((condition, record, calls(record)))
    local = any(c["provider"] == "local" for _, _, cs in records for c in cs)
    providers = PROVIDERS + (("local",) if local else ())

    # Upper bound for an unmetered call: the largest metered input of a call of
    # the same provider and role in the run, uncached.
    unmetered_input: dict[tuple[str, str], int] = defaultdict(int)
    for _, _, cs in records:
        for c in cs:
            if c["used"]:
                key = (c["provider"], c["role"])
                unmetered_input[key] = max(unmetered_input[key], c["input"])

    def cost_of(c: dict) -> float:
        return usd(c["model"], c["input"] - c["cached"], c["cached"], c["output"])

    rows = []
    sent: dict[str, set] = defaultdict(set)
    for condition, record, cs in records:
        case = record["case_id"].split("/")[-1]
        trial = trials.get((condition, case, int(record["attempt"])))
        if trial is None:
            raise SystemExit(f"{condition}/{case}: no row in trials.csv")
        cost = upper = 0.0
        for c in cs:
            sent[f"{c['provider']} {c['role']}"].add(
                json.dumps(
                    {"effort": c["effort"], "temperature": c["temperature"]},
                    sort_keys=True,
                )
            )
            if c["used"]:
                part = cost_of(c)
                cost += part
                upper += part
            else:
                bound = unmetered_input[(c["provider"], c["role"])]
                upper += usd(c["model"], bound, 0, c["max_output"])
        used = [c for c in cs if c["used"]]
        row = {
            "condition": condition,
            "case": case,
            "attempt": record["attempt"],
            "passed": trial["passed"],
            "path_ms": trial["path_ms"],
            "blocking_ms": trial["blocking_ms"],
            "llm_total_ms": trial["llm_total_ms"],
            "model_calls": len(cs),
            "reply_calls": sum(c["role"] == "reply" for c in cs),
            "check_calls": sum(c["role"] == "check" for c in cs),
            "unmetered_calls": sum(not c["used"] for c in cs),
            "input_tokens": sum(c["input"] for c in used),
            "cached_input_tokens": sum(c["cached"] for c in used),
            "output_tokens": sum(c["output"] for c in used),
            "reasoning_tokens": sum(c["reasoning"] for c in used),
        }
        for p in providers:
            mine = [c for c in cs if c["provider"] == p]
            done = [c for c in mine if c["used"]]
            row[f"{p}_calls"] = len(mine)
            row[f"{p}_input_tokens"] = sum(c["input"] for c in done)
            row[f"{p}_cached_input_tokens"] = sum(c["cached"] for c in done)
            row[f"{p}_output_tokens"] = sum(c["output"] for c in done)
            row[f"{p}_cost_usd"] = round(sum(cost_of(c) for c in done), 6)
        row["cost_usd"] = round(cost, 6)
        row["cost_usd_upper"] = round(upper, 6)
        rows.append(row)
    # A trial that ended before its first turn (for example, it timed out
    # waiting for its memorome) has no spans and so made no model call. It is
    # listed in cost.json instead of in telemetry.csv.
    spanned = {(r["condition"], r["case"], int(r["attempt"])) for r in rows}
    without_spans = sorted(k for k in trials if k not in spanned)
    for condition, case, attempt in without_spans:
        if trials[(condition, case, attempt)]["error"] in ("", "False", "None"):
            raise SystemExit(f"{condition}/{case}/{attempt}: no spans but no error in trials.csv")

    with open(root / "telemetry.csv", "w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

    memorome_tokens = chars(sorted(MEMOROME.rglob("*.md"))) / CHARS_PER_TOKEN
    user_chars = {}
    for case_path in PACK.glob("rules/*/cases/*/case.yaml"):
        case = yaml.safe_load(case_path.read_text())
        lines = [
            m["content"]
            for m in case["fixture"]["config"].get("history") or []
            if m["role"] == "user"
        ]
        lines += [
            a["content"]
            for a in case["actions"]
            if a.get("kind") == "message" and a.get("role") == "user"
        ]
        user_chars[case["id"].split("/")[-1]] = sum(len(t) for t in lines)
    embed_tokens = sum(
        memorome_tokens + 2 * user_chars[r["case"]] / CHARS_PER_TOKEN for r in rows
    )
    embed_usd = usd(args.embed_model, int(embed_tokens), 0, 0)

    def totals(subset: list[dict]) -> dict:
        keys = (
            "model_calls",
            "unmetered_calls",
            "input_tokens",
            "cached_input_tokens",
            "output_tokens",
            "reasoning_tokens",
        )
        out = {k: sum(int(r[k]) for r in subset) for k in keys}
        out["trials"] = len(subset)
        out["by_provider"] = {
            p: {
                "calls": sum(r[f"{p}_calls"] for r in subset),
                "input_tokens": sum(r[f"{p}_input_tokens"] for r in subset),
                "cached_input_tokens": sum(
                    r[f"{p}_cached_input_tokens"] for r in subset
                ),
                "output_tokens": sum(r[f"{p}_output_tokens"] for r in subset),
                "cost_usd": round(sum(r[f"{p}_cost_usd"] for r in subset), 4),
            }
            for p in providers
            if any(r[f"{p}_calls"] for r in subset)
        }
        out["cost_usd"] = round(sum(r["cost_usd"] for r in subset), 4)
        out["cost_usd_upper"] = round(sum(r["cost_usd_upper"] for r in subset), 4)
        out["cost_usd_per_trial"] = round(out["cost_usd"] / len(subset), 6)
        return out

    by_condition = defaultdict(list)
    for r in rows:
        by_condition[r["condition"]].append(r)
    run = totals(rows)
    summary = {
        "prices_usd_per_mtok": {
            k: v for k, v in PRICES.items() if k not in LOCAL_MODELS or local
        },
        "price_source": {**PRICE_SOURCE, **({"local": LOCAL_SOURCE} if "local" in providers else {})},
        "unmetered_call_upper_bound": {
            "input_tokens": {
                f"{p} {r}": n for (p, r), n in sorted(unmetered_input.items())
            },
            "output_tokens": "max_output_tokens (OpenAI) or max_tokens (Anthropic) of the call",
        },
        "request_fields_sent": {
            role: sorted(json.loads(s) for s in v) for role, v in sorted(sent.items())
        },
        **(
            {
                "anthropic_request_from_code": {
                    "max_tokens": ANTHROPIC_MAX_TOKENS,
                    "temperature": "not sent",
                    "top_p": "not sent",
                    "thinking": "not sent (the model's own default applies)",
                    "cache_control": "not sent",
                    "source": "Kodama 70dcabb internal/model/adapt/anthropic.go; "
                    "no span records the Anthropic request body",
                }
            }
            if any(k.startswith("anthropic") for k in sent)
            else {}
        ),
        "conditions": {c: totals(rs) for c, rs in sorted(by_condition.items())},
        "run": run,
        "embeddings_estimate": {
            "tokens": int(embed_tokens),
            "cost_usd": round(embed_usd, 4),
            "method": "fixture memorome characters per trial plus twice the case's user-line "
            "characters, at 4 characters per token",
            **(
                {"model": args.embed_model}
                if args.embed_model != "text-embedding-3-small"
                else {}
            ),
        },
        "total_usd": round(run["cost_usd"] + embed_usd, 4),
        "total_usd_upper": round(run["cost_usd_upper"] + embed_usd, 4),
        **(
            {
                "trials_without_spans": [
                    {
                        "condition": c,
                        "case": k,
                        "attempt": a,
                        "error": trials[(c, k, a)]["error"],
                    }
                    for c, k, a in without_spans
                ]
            }
            if without_spans
            else {}
        ),
    }
    (root / "cost.json").write_text(
        json.dumps(summary, indent=2, sort_keys=False) + "\n"
    )
    print(
        json.dumps(
            {k: summary[k] for k in ("run", "total_usd", "total_usd_upper")}, indent=1
        )
    )


if __name__ == "__main__":
    main()
