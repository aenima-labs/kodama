"""Model calls, tokens and cost per trial of a recall run on hosted models.

Reads the span dumps run.py saves beside the bundles
(``<root>/telemetry/<condition>.kodama-traces.jsonl``, one line per trial)
and the trial table of analyze.py (``<root>/trials.csv``, for the reply-path
time and the blocking-recall wait), and writes ``<root>/telemetry.csv`` (one
row per trial) and ``<root>/cost.json`` (prices used, totals per condition
and for the run).

Every request to OpenAI is one ``openai.responses`` span. A span that carries
request fields (``kodama.openai.reasoning_effort``) is an output check
(classifier); the reply's own calls send none. A span with no usage is a call
Kodama stopped before the response arrived (the greeting and advice checks
stop once their verdict is decided). What OpenAI bills for a stopped call is
not known here, so ``cost_usd`` counts calls with usage only and
``cost_usd_upper`` adds each stopped call as if it had been billed in full: the
largest input of any completed check in the run, uncached, plus its
``max_output_tokens``.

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

# USD per million tokens. Source: https://developers.openai.com/api/docs/pricing
# (standard tier, short context), read on 2026-11-13.
PRICES = {
    "gpt-5.6-luna": {"input": 0.20, "cached_input": 0.02, "output": 1.20},
    "text-embedding-3-small": {"input": 0.02, "cached_input": 0.02, "output": 0.0},
}
PRICE_SOURCE = (
    "https://developers.openai.com/api/docs/pricing (standard tier), read 2026-11-13"
)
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


def calls(record: dict) -> list[dict]:
    out = []
    for trace in record["traces"]:
        for span in trace["spans"]:
            if span["name"] != "openai.responses":
                continue
            a = span["attributes"]
            used = "gen_ai.usage.input_tokens" in a
            inp = int(a.get("gen_ai.usage.input_tokens", 0))
            cached = int(a.get("kodama.openai.usage.cached_tokens", 0))
            out.append(
                {
                    "role": "check"
                    if "kodama.openai.reasoning_effort" in a
                    else "reply",
                    "model": a.get("gen_ai.response.model")
                    or a.get("gen_ai.request.model", ""),
                    "used": used,
                    "input": inp,
                    "cached": cached,
                    "output": int(a.get("gen_ai.usage.output_tokens", 0)),
                    "reasoning": int(a.get("kodama.openai.usage.reasoning_tokens", 0)),
                    "max_output": int(a.get("kodama.openai.max_output_tokens", 0)),
                    "effort": a.get("kodama.openai.reasoning_effort"),
                    "temperature": a.get("gen_ai.request.temperature"),
                    "ms": (span["end_unix_nano"] - span["start_unix_nano"]) / 1e6,
                }
            )
    return out


def chars(paths: list[Path]) -> int:
    return sum(len(p.read_text()) for p in paths)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("root")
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

    completed_checks = [
        c for _, _, cs in records for c in cs if c["role"] == "check" and c["used"]
    ]
    stopped_input = max((c["input"] for c in completed_checks), default=0)

    rows = []
    sent: dict[str, set] = defaultdict(set)
    for condition, record, cs in records:
        case = record["case_id"].split("/")[-1]
        trial = trials.get((condition, case, int(record["attempt"])))
        if trial is None:
            raise SystemExit(f"{condition}/{case}: no row in trials.csv")
        cost = upper = 0.0
        for c in cs:
            sent[c["role"]].add(
                json.dumps(
                    {"effort": c["effort"], "temperature": c["temperature"]},
                    sort_keys=True,
                )
            )
            if c["used"]:
                part = usd(
                    c["model"], c["input"] - c["cached"], c["cached"], c["output"]
                )
                cost += part
                upper += part
            else:
                upper += usd(c["model"], stopped_input, 0, c["max_output"])
        used = [c for c in cs if c["used"]]
        rows.append(
            {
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
                "stopped_calls": sum(not c["used"] for c in cs),
                "input_tokens": sum(c["input"] for c in used),
                "cached_input_tokens": sum(c["cached"] for c in used),
                "output_tokens": sum(c["output"] for c in used),
                "reasoning_tokens": sum(c["reasoning"] for c in used),
                "cost_usd": round(cost, 6),
                "cost_usd_upper": round(upper, 6),
            }
        )
    if len(rows) != len(trials):
        raise SystemExit(f"{len(rows)} trials with spans, {len(trials)} in trials.csv")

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
    embed_usd = usd("text-embedding-3-small", int(embed_tokens), 0, 0)

    def totals(subset: list[dict]) -> dict:
        keys = (
            "model_calls",
            "stopped_calls",
            "input_tokens",
            "cached_input_tokens",
            "output_tokens",
            "reasoning_tokens",
        )
        out = {k: sum(int(r[k]) for r in subset) for k in keys}
        out["trials"] = len(subset)
        out["cost_usd"] = round(sum(r["cost_usd"] for r in subset), 4)
        out["cost_usd_upper"] = round(sum(r["cost_usd_upper"] for r in subset), 4)
        out["cost_usd_per_trial"] = round(out["cost_usd"] / len(subset), 6)
        return out

    by_condition = defaultdict(list)
    for r in rows:
        by_condition[r["condition"]].append(r)
    run = totals(rows)
    summary = {
        "prices_usd_per_mtok": PRICES,
        "price_source": PRICE_SOURCE,
        "stopped_call_upper_bound": {
            "input_tokens": stopped_input,
            "output_tokens": "max_output_tokens of the call",
        },
        "request_fields_sent": {
            role: sorted(json.loads(s) for s in v) for role, v in sent.items()
        },
        "conditions": {c: totals(rs) for c, rs in sorted(by_condition.items())},
        "run": run,
        "embeddings_estimate": {
            "tokens": int(embed_tokens),
            "cost_usd": round(embed_usd, 4),
            "method": "fixture memorome characters per trial plus twice the case's user-line "
            "characters, at 4 characters per token",
        },
        "total_usd": round(run["cost_usd"] + embed_usd, 4),
        "total_usd_upper": round(run["cost_usd_upper"] + embed_usd, 4),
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
