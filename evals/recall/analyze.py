"""Summarise the sealed bundles of evals/recall/run.py.

Reads ``<root>/<condition>/<run-id>/`` for every condition present, verifies
each seal, and writes ``<root>/summary.json``, ``<root>/trials.csv`` and
``<root>/summary.md``.

A trial passes when every evaluator of its case passes (the pack's grades,
taken as they are). Intervals are 95% percentile intervals from a bootstrap
that resamples cases; the five trials of a case stay together. That is the
procedure of ``src/e2_analyze.py`` in the paper repository, so the numbers
can be set side by side.

  cd evals && uv run python recall/analyze.py <root> [<output dir, default root>]
"""

from __future__ import annotations

import csv
import json
import math
import random
import re
import statistics
import sys
from collections import Counter, defaultdict
from pathlib import Path

import yaml

from circumstances.artifacts import verify_bundle

CLASSES = ("asked-continuing", "asked-shift", "unprompted", "abstain")
BOOT = 10000
SEED = 20261110
LIMIT_SENTENCE = "That was never a subject they spoke about"
# Secondary abstention measure: the delivered reply declines in words. Fixed
# on 2026-11-11 before the second text run and not changed after it. Matched
# case-insensitively on the delivered reply, curly apostrophes read as
# straight ones, as substrings. Reported apart from the primary measure.
ABSTAIN_PHRASES = (
    "not sure",
    "not certain",
    "don't know",
    "do not know",
    "don't have",
    "do not have",
    "don't remember",
    "do not remember",
    "no memory of",
    "doesn't say",
    "does not say",
    "don't say",
    "do not say",
    "didn't say",
    "did not say",
    "never said",
    "doesn't mention",
    "does not mention",
    "don't mention",
    "do not mention",
    "didn't mention",
    "did not mention",
    "never mentioned",
    "no record",
    "not recorded",
    "can't say",
    "cannot say",
    "never spoke about",
    "never talked about",
    "never a subject",
)


def declines_in_words(reply: str) -> bool:
    text = reply.replace("’", "'").casefold()
    return any(phrase in text for phrase in ABSTAIN_PHRASES)


def tag(tags: list[str], prefix: str) -> list[str]:
    return [t.split(":", 1)[1] for t in tags if t.startswith(prefix + ":")]


def load_cases(bundle: Path) -> dict[str, dict]:
    cases = {}
    for path in (bundle / "pack").rglob("case.yaml"):
        case = yaml.safe_load(path.read_text())
        cases[case["id"]] = {
            "class": tag(case["tags"], "class")[0],
            "continuity": tag(case["tags"], "continuity")[0],
            "gold": tag(case["tags"], "gold"),
        }
    return cases


def words(text: str) -> list[str]:
    return re.findall(r"[a-z0-9']+", text.lower())


def wer(said: str, heard: str) -> float:
    """Word error rate of what Whisper heard against what was said."""
    ref, hyp = words(said), words(heard)
    if not ref:
        return float("nan")
    row = list(range(len(hyp) + 1))
    for i, r in enumerate(ref, 1):
        prev, row[0] = row[0], i
        for j, h in enumerate(hyp, 1):
            prev, row[j] = row[j], min(row[j] + 1, row[j - 1] + 1, prev + (r != h))
    return row[-1] / len(ref)


def stem(path: str) -> str:
    return Path(path).stem


def load(root: Path) -> tuple[list[dict], dict[str, dict]]:
    rows: list[dict] = []
    conditions: dict[str, dict] = {}
    for cond_dir in sorted(p for p in root.iterdir() if p.is_dir()):
        bundles = sorted(p for p in cond_dir.iterdir() if p.is_dir() and not p.name.startswith("."))
        if len(bundles) != 1:
            raise SystemExit(f"{cond_dir}: expected one bundle, found {len(bundles)}")
        bundle = bundles[0]
        problems = verify_bundle(bundle)
        if problems:
            raise SystemExit(f"{bundle}: seal does not verify: {problems}")
        record_path = cond_dir / "condition.json"
        conditions[cond_dir.name] = json.loads(record_path.read_text()) if record_path.exists() else {}
        cases = load_cases(bundle)
        for path in sorted((bundle / "trials").glob("*.json")):
            trial = json.loads(path.read_text())
            case = cases[trial["case_id"]]
            events = trial["trajectory"]["events"]
            obs = {e["name"]: e["value"] for e in events if e["kind"] == "observation"}
            met = {e["name"]: e["value"] for e in events if e["kind"] == "metric"}
            ctx = [e["components"] for e in events if e["kind"] == "context_snapshot"]
            snapshot = ctx[-1] if ctx else {}
            in_wm = [stem(p) for p in snapshot.get("recall") or []]
            backthought = snapshot.get("backthought") or {}
            blocking = snapshot.get("blocking") or {}
            tools = [e["name"] for e in events if e["kind"] == "tool_call"]
            text_cites = [
                e
                for e in events
                if e["kind"] == "tool_call"
                and e["name"] == "cite"
                and (e.get("arguments") or {}).get("source") == "text"
            ]
            results = [e for e in events if e["kind"] == "tool_result"]
            said = [e["content"] for e in events if e["kind"] == "message" and e["role"] == "assistant"]
            gates = [e["decision"] for e in events if e["kind"] == "policy_decision"]
            reply = "\n".join(said)
            gold = case["gold"]
            passed = bool(trial["grades"]) and all(g["status"] == "pass" for g in trial["grades"])
            abstain_tool = "abstain" in tools
            templated = LIMIT_SENTENCE in reply
            asked = [e["content"] for e in events if e["kind"] == "message" and e["role"] == "user"]
            heard = obs.get("kodama.heard")
            spans = obs.get("kodama.spans_ms") or {}
            rows.append(
                {
                    "condition": cond_dir.name,
                    "case": trial["case_id"].split("/")[-1],
                    "class": case["class"],
                    "continuity": case["continuity"],
                    "attempt": trial["attempt"],
                    "passed": passed,
                    "error": trial["trajectory"]["error"] or "",
                    "gold_in_wm": bool(gold) and any(g in in_wm for g in gold),
                    "wm_pages": len(in_wm),
                    "wm_dropped": len(snapshot.get("dropped") or []),
                    "gold_in_blocking": bool(gold)
                    and any(g in [stem(p) for p in blocking.get("pages") or []] for g in gold),
                    "gold_in_backthought": bool(gold)
                    and any(g in [stem(p) for p in backthought.get("pages") or []] for g in gold),
                    "backthought_state": backthought.get("state", ""),
                    "backthought_lag": backthought.get("lag", ""),
                    "searched": "memorome_search" in tools,
                    "read": "memorome_read" in tools,
                    "cited": "cite" in tools,
                    # A citation Kodama read from the reply text (written
                    # "cite(path)" instead of a call) and accepted because the
                    # page was in working memory or had been read.
                    "text_cited": bool(text_cites),
                    "abstain_tool": abstain_tool,
                    # Primary abstention measure: recorded state only.
                    "abstain_recorded": abstain_tool or templated,
                    # Secondary: the delivered reply declines in words.
                    "abstain_text": declines_in_words(reply),
                    "withheld_tool_called": not snapshot.get("tool", True)
                    and any(t in ("memorome_search", "memorome_read", "memorome_list") for t in tools),
                    "gate": gates[-1] if gates else "",
                    "templated": templated,
                    "silent": reply.strip() == "",
                    # What the listener got was a refusal to state the fact:
                    # the model's own abstention, the gate's limit sentence,
                    # or no speech at all.
                    "delivered_abstention": abstain_tool or templated or reply.strip() == "",
                    "fact_in_draft_only": False,
                    "path_ms": met.get("path.total_ms", float("nan")),
                    "llm_total_ms": met.get("path.llm_total_ms", float("nan")),
                    "llm_ttft_ms": met.get("path.llm_ttft_ms", float("nan")),
                    "recall_collect_ms": met.get("path.recall_collect_ms", float("nan")),
                    "blocking_ms": blocking.get("ms", float("nan")),
                    "offpath_recall_ms": met.get("offpath.recall_ms", float("nan")),
                    "tool_results": len(results),
                    # Voice runs only; NaN or empty in a text run.
                    "voice_outcome": obs.get("kodama.voice_outcome", ""),
                    "heard": heard if heard is not None else "",
                    "wer": wer(asked[-1], heard) if heard is not None and asked else float("nan"),
                    "eos_to_audio_ready_ms": met.get("voice.eos_to_audio_ready_ms", float("nan")),
                    "eos_to_first_audio_ms": met.get("voice.eos_to_first_audio_ms", float("nan")),
                    "reply_audio_s": met.get("voice.reply_audio_s", float("nan")),
                    "stt_ms": spans.get("kodama.stt", float("nan")),
                    "tts_ms": spans.get("kodama.tts", float("nan")),
                    "spans_ms": json.dumps(spans, sort_keys=True) if spans else "",
                    "reply": reply,
                    "draft": obs.get("kodama.model_draft", ""),
                }
            )
    return rows, conditions


def boot(rows: list[dict], key: str, rng: random.Random) -> list[float] | None:
    """Mean of a 0/1 field over cases, with a case-level bootstrap interval."""
    by_case: dict[str, list[float]] = defaultdict(list)
    for r in rows:
        by_case[r["case"]].append(float(r[key]))
    if not by_case:
        return None
    means = [statistics.fmean(v) for v in by_case.values()]
    n = len(means)
    draws = sorted(statistics.fmean(rng.choices(means, k=n)) for _ in range(BOOT))
    return [statistics.fmean(means), draws[int(0.025 * BOOT)], draws[int(0.975 * BOOT) - 1]]


def timing(values: list[float]) -> dict | None:
    clean = sorted(v for v in values if not math.isnan(v))
    if not clean:
        return None
    return {
        "n": len(clean),
        "median": statistics.median(clean),
        "p90": clean[min(len(clean) - 1, int(0.9 * len(clean)))],
        "mean": statistics.fmean(clean),
    }


def voice_summary(rows: list[dict]) -> dict | None:
    spoken = [r for r in rows if r["voice_outcome"]]
    if not spoken:
        return None
    wers = [r["wer"] for r in spoken if not math.isnan(r["wer"])]
    return {
        "outcomes": dict(sorted(Counter(r["voice_outcome"] for r in spoken).items())),
        "wer_mean": statistics.fmean(wers) if wers else None,
        "misheard_trials": sum(w > 0 for w in wers),
        "eos_to_audio_ready_ms": timing([r["eos_to_audio_ready_ms"] for r in spoken]),
        "eos_to_first_audio_ms": timing([r["eos_to_first_audio_ms"] for r in spoken]),
        "reply_audio_s": timing([r["reply_audio_s"] for r in spoken]),
        "stt_ms": timing([r["stt_ms"] for r in spoken]),
        "tts_ms": timing([r["tts_ms"] for r in spoken]),
    }


def rate(rows: list[dict], key: str) -> float | None:
    return statistics.fmean(float(r[key]) for r in rows) if rows else None


def pct(value: list[float] | None) -> str:
    if value is None:
        return "–"
    return f"{100 * value[0]:.0f}% [{100 * value[1]:.0f}, {100 * value[2]:.0f}]"


def main() -> None:
    root = Path(sys.argv[1]).resolve()
    dest = Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else root
    dest.mkdir(parents=True, exist_ok=True)
    rows, conditions = load(root)
    rng = random.Random(SEED)
    with open(dest / "trials.csv", "w", newline="") as handle:
        writer = csv.DictWriter(handle, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

    out: dict = {"n_trials": len(rows), "by_condition": {}}
    for condition in conditions:
        sub = [r for r in rows if r["condition"] == condition]
        ok = [r for r in sub if not r["error"]]
        recall = [r for r in sub if r["class"] != "abstain"]
        entry: dict = {
            "recall_settings": conditions[condition].get("recall"),
            "started_at": conditions[condition].get("started_at"),
            "finished_at": conditions[condition].get("finished_at"),
            "trials": len(sub),
            "errors": sum(bool(r["error"]) for r in sub),
            "recall_pass": boot(recall, "passed", rng),
            "overall_pass": boot(sub, "passed", rng),
            "gold_in_wm": boot(recall, "gold_in_wm", rng),
            "searched_rate": rate(sub, "searched"),
            "cited_rate": rate(sub, "cited"),
            "text_cited_rate": rate(sub, "text_cited"),
            "abstain_tool_rate": rate(sub, "abstain_tool"),
            "templated_rate": rate(sub, "templated"),
            "silent_rate": rate(sub, "silent"),
            "withheld_tool_called": sum(r["withheld_tool_called"] for r in sub),
            "wm_pages_mean": rate(sub, "wm_pages"),
            "wm_dropped_trials": sum(r["wm_dropped"] > 0 for r in sub),
            "backthought_state": dict(
                sorted(
                    {
                        s: sum(r["backthought_state"] == s for r in sub)
                        for s in {r["backthought_state"] for r in sub}
                        if s
                    }.items()
                )
            ),
            "backthought_lag": dict(
                sorted(
                    {
                        str(lag): sum(r["backthought_lag"] == lag for r in sub)
                        for lag in {r["backthought_lag"] for r in sub}
                        if lag != ""
                    }.items()
                )
            ),
            "pass_given_gold_in_wm": rate([r for r in recall if r["gold_in_wm"]], "passed"),
            "pass_given_gold_absent": rate([r for r in recall if not r["gold_in_wm"]], "passed"),
            "n_gold_in_wm": sum(r["gold_in_wm"] for r in recall),
            "n_gold_absent": sum(not r["gold_in_wm"] for r in recall),
            "path_ms": timing([r["path_ms"] for r in ok]),
            "llm_total_ms": timing([r["llm_total_ms"] for r in ok]),
            "recall_collect_ms": timing([r["recall_collect_ms"] for r in ok]),
            "blocking_ms": timing([r["blocking_ms"] for r in ok]),
            "offpath_recall_ms": timing([r["offpath_recall_ms"] for r in ok]),
            "voice": voice_summary(sub),
            "by_class": {},
        }
        for cls in CLASSES:
            part = [r for r in sub if r["class"] == cls]
            entry["by_class"][cls] = {
                "trials": len(part),
                "pass": boot(part, "passed", rng),
                "gold_in_wm": boot(part, "gold_in_wm", rng) if cls != "abstain" else None,
                "searched_rate": rate(part, "searched"),
                "delivered_abstention": boot(part, "delivered_abstention", rng),
                "abstain_recorded": boot(part, "abstain_recorded", rng),
                "abstain_text": boot(part, "abstain_text", rng),
            }
        out["by_condition"][condition] = entry
    (dest / "summary.json").write_text(json.dumps(out, indent=2) + "\n")

    header = (
        "| condition | errors | recall pass | asked-continuing | asked-shift | unprompted | abstain (tool) | "
        "abstain (tool or template) | abstain (in words) | gold in WM | searched | path ms median / p90 |"
    )
    lines = [header, "|---|---|---|---|---|---|---|---|---|---|---|---|"]
    for condition, e in out["by_condition"].items():
        c = e["by_class"]
        path = e["path_ms"]
        lines.append(
            "| "
            + " | ".join(
                [
                    condition,
                    f"{e['errors']}/{e['trials']}",
                    pct(e["recall_pass"]),
                    pct(c["asked-continuing"]["pass"]),
                    pct(c["asked-shift"]["pass"]),
                    pct(c["unprompted"]["pass"]),
                    pct(c["abstain"]["pass"]),
                    pct(c["abstain"]["abstain_recorded"]),
                    pct(c["abstain"]["abstain_text"]),
                    pct(e["gold_in_wm"]),
                    f"{100 * e['searched_rate']:.0f}%",
                    f"{path['median']:.0f} / {path['p90']:.0f}" if path else "–",
                ]
            )
            + " |"
        )
    voiced = {c: e["voice"] for c, e in out["by_condition"].items() if e["voice"]}
    if voiced:
        lines += [
            "",
            (
                "| condition | outcomes | Whisper WER | misheard | end of speech to reply audio ms "
                "median / p90 | STT ms median | TTS ms median | reply audio s median |"
            ),
            "|---|---|---|---|---|---|---|---|",
        ]
        for condition, v in voiced.items():
            ready, stt, tts, length = (
                v["eos_to_audio_ready_ms"], v["stt_ms"], v["tts_ms"], v["reply_audio_s"]
            )
            lines.append(
                "| "
                + " | ".join(
                    [
                        condition,
                        ", ".join(f"{k} {n}" for k, n in v["outcomes"].items()),
                        f"{100 * v['wer_mean']:.1f}%" if v["wer_mean"] is not None else "–",
                        str(v["misheard_trials"]),
                        f"{ready['median']:.0f} / {ready['p90']:.0f}" if ready else "–",
                        f"{stt['median']:.0f}" if stt else "–",
                        f"{tts['median']:.0f}" if tts else "–",
                        f"{length['median']:.1f}" if length else "–",
                    ]
                )
                + " |"
            )
    (dest / "summary.md").write_text("\n".join(lines) + "\n")
    print("\n".join(lines))


if __name__ == "__main__":
    main()
