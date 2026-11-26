"""Summarise the sealed bundles of evals/recall/run.py.

Reads ``<root>/<condition>/<run-id>/`` for every condition present, verifies
each seal, and writes ``<root>/summary.json``, ``<root>/trials.csv`` and
``<root>/summary.md``.

A trial passes when every evaluator of its case passes (the pack's grades,
taken as they are). Intervals are 95% percentile intervals from a bootstrap
that resamples cases; the five trials of a case stay together. That is the
procedure of ``src/e2_analyze.py`` in the paper repository, so the numbers
can be set side by side.

A voice run also gets on-time correctness, which scores speed and correctness
together, and ``<root>/on_time_curve.csv``. A trial scores 1 when its correct
answer starts at the end of the listener's speech, falling linearly to 0 at a
horizon; a wrong, late or unspoken answer scores 0. The mean over trials is
the area under the curve "share of trials whose correct answer has started by
time t", up to the horizon. The clock runs to the answer, not to the first
sound, so an early filler does not raise the score.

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

# asked-carry (pack 1.1.0): the listener asks for a detail of the note the
# lead-in already quotes. It is summarised only when a run has such trials,
# so the output for a run of the 40 original cases is unchanged.
CLASSES = ("asked-continuing", "asked-shift", "unprompted", "abstain", "asked-carry")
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


# On-time correctness. Fixed on 2026-11-12 from the voice bundles of Kodama
# f992ca3, before any change to how Kodama speaks.
HORIZONS_S = (10, 5)
SILENCE_TOLERANCE_MS = 1000.0
CORRECT_BY_S = (5, 8, 10)
CURVE_STEP_S = 0.5
CURVE_END_S = 20.0
ON_TIME_SEED = SEED + 1

# One stretch of Kodama's speech: its start in milliseconds after the end of
# the listener's speech, its length in milliseconds, and the text it speaks.
Segment = tuple[float, float, str]


def answer_ms(segments: list[Segment], keys: list[str]) -> float:
    """When the answer starts being spoken, after the end of the listener's speech.

    With key strings (a recall case) it is the start of the first one spoken,
    placed inside its segment in proportion to its character offset; Piper
    speaks at a near-constant rate, so this is an estimate good to a fraction
    of a second. Without key strings (an abstention case) the reply as a
    whole is the answer, so it is the start of the first segment. NaN when
    nothing was spoken or no key string is in what was spoken.
    """
    if not segments:
        return float("nan")
    if not keys:
        return segments[0][0]
    for start, length, text in segments:
        folded = text.casefold()
        offsets = [o for o in (folded.find(k.casefold()) for k in keys) if o >= 0]
        if offsets:
            return start + length * min(offsets) / len(folded)
    return float("nan")


def voice_segments(
    clips: list[dict], speech: dict | None, first_audio: float, audio_s: float, reply: str
) -> list[Segment]:
    """The reply as the listener heard it: one segment per audio clip.

    With speech.clauses on, Kodama records the text of each clip (the early
    clause, then the rest) and the listener bot records when each clip
    played. Without it, or when the counts do not match, the reply is one
    segment from the first audio.
    """
    if clips and speech:
        texts = [c.get("text", "") for c in speech.get("clips") or []]
        if speech.get("rest"):
            texts.append(speech["rest"])
        if len(texts) == len(clips) and all(c.get("audio_s") is not None for c in clips):
            return [(c["play_ms"], 1000 * c["audio_s"], t) for c, t in zip(clips, texts)]
    if reply.strip() and not math.isnan(first_audio) and not math.isnan(audio_s):
        return [(first_audio, 1000 * audio_s, reply)]
    return []


def dead_air_ms(segments: list[Segment], tolerance: float = SILENCE_TOLERANCE_MS) -> float:
    """Silence beyond a tolerance: before the first segment and between segments."""
    if not segments:
        return float("nan")
    total, clock = 0.0, 0.0
    for start, length, _ in segments:
        total += max(0.0, start - clock - tolerance)
        clock = max(clock, start + length)
    return total


def on_time(passed: bool, answer: float, horizon_s: float) -> float:
    if not passed or math.isnan(answer):
        return 0.0
    return max(0.0, 1.0 - answer / (1000 * horizon_s))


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
            # The strings of which the key-fact evaluator wants one.
            "keys": [
                key
                for evaluator in case.get("evaluators") or []
                if evaluator["type"] == "smoke.text"
                for key in (evaluator.get("config") or {}).get("contains_any") or []
            ],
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


def recall_fields(snapshot: dict) -> dict:
    """The recall record of a turn, in the terms this analysis reports.

    A current backend records where recall sat (``mode``), the recall the
    reply waited for (``wait``) and its read of the background jobs
    (``background``). Bundles made on the w003 branch have ``blocking`` and
    ``backthought`` instead. Both are read into the same fields:

    - ``blocking``: ``pages`` and ``ms`` of the recall the reply waited for;
    - ``backthought``: ``pages`` of the background result the reply used,
      ``state`` (ready, missing, stale) and ``lag``, its age in utterances.
    """
    if "wait" not in snapshot and "background" not in snapshot and "mode" not in snapshot:
        return {
            "mode": "",
            "blocking": snapshot.get("blocking") or {},
            "backthought": snapshot.get("backthought") or {},
            "still_running": False,
        }
    wait = snapshot.get("wait") or {}
    background = snapshot.get("background")
    backthought: dict = {}
    if isinstance(background, dict):
        used = background.get("used")
        if isinstance(used, dict):
            backthought = {
                "state": "ready",
                "pages": used.get("pages") or [],
                "lag": background.get("age_utterances", ""),
            }
        elif background.get("dropped_stale"):
            backthought = {"state": "stale", "pages": [], "lag": background.get("age_utterances", "")}
        else:
            backthought = {"state": "missing", "pages": [], "lag": ""}
    return {
        "mode": str(snapshot.get("mode") or ""),
        "blocking": {"pages": wait.get("pages") or [], "ms": wait.get("ms", float("nan"))} if wait else {},
        "backthought": backthought,
        "still_running": bool((background or {}).get("still_running")),
    }


def draft_text(value: object) -> str:
    """The model's ungated draft; older bundles stored it as plain text."""
    if isinstance(value, dict):
        return str(value.get("text") or "")
    return str(value or "")


def load(root: Path) -> tuple[list[dict], dict[str, dict]]:
    rows: list[dict] = []
    conditions: dict[str, dict] = {}
    # run.py writes the span dumps to <root>/telemetry/, beside the conditions.
    for cond_dir in sorted(p for p in root.iterdir() if p.is_dir() and p.name != "telemetry"):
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
            placed = recall_fields(snapshot)
            backthought, blocking = placed["backthought"], placed["blocking"]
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
            voiced = "kodama.voice_outcome" in obs
            first_audio = met.get("voice.eos_to_first_audio_ms", float("nan"))
            audio_s = met.get("voice.reply_audio_s", float("nan"))
            speech = obs.get("kodama.speech")
            segments = voice_segments(
                obs.get("kodama.voice_clips") or [], speech, first_audio, audio_s, reply
            )
            answer = answer_ms(segments, case["keys"])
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
                    "recall_mode": placed["mode"],
                    "background_still_running": placed["still_running"],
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
                    "reply_audio_s": audio_s,
                    "answer_ms": answer,
                    "clips": len(segments),
                    "early": (speech or {}).get("early", ""),
                    "withheld": bool((speech or {}).get("withheld")),
                    "dead_air_ms": dead_air_ms(segments),
                    **{
                        f"on_time_{h}": on_time(passed, answer, h) if voiced else float("nan")
                        for h in HORIZONS_S
                    },
                    "stt_ms": spans.get("kodama.stt", float("nan")),
                    "tts_ms": spans.get("kodama.tts", float("nan")),
                    "spans_ms": json.dumps(spans, sort_keys=True) if spans else "",
                    "reply": reply,
                    "draft": draft_text(obs.get("kodama.model_draft", "")),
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


def correct_by(rows: list[dict], t_s: float) -> float:
    """Share of trials whose correct answer has started by t_s."""
    if not rows:
        return float("nan")
    return statistics.fmean(r["passed"] and r["answer_ms"] <= 1000 * t_s for r in rows)


def voice_summary(rows: list[dict], rng: random.Random) -> dict | None:
    spoken = [r for r in rows if r["voice_outcome"]]
    if not spoken:
        return None
    wers = [r["wer"] for r in spoken if not math.isnan(r["wer"])]
    recall = [r for r in spoken if r["class"] != "abstain"]
    return {
        "on_time_recall": {str(h): boot(recall, f"on_time_{h}", rng) for h in HORIZONS_S},
        "on_time_all": {str(h): boot(spoken, f"on_time_{h}", rng) for h in HORIZONS_S},
        "correct_by_s": {str(t): correct_by(recall, t) for t in CORRECT_BY_S} if recall else None,
        "answer_ms": timing([r["answer_ms"] for r in recall if r["passed"]]),
        "dead_air_ms": timing([r["dead_air_ms"] for r in spoken]),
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


def score(value: list[float] | None) -> str:
    if value is None:
        return "–"
    return f"{value[0]:.2f} [{value[1]:.2f}, {value[2]:.2f}]"


def main() -> None:
    root = Path(sys.argv[1]).resolve()
    dest = Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else root
    dest.mkdir(parents=True, exist_ok=True)
    rows, conditions = load(root)
    carry = any(r["class"] == "asked-carry" for r in rows)
    rng = random.Random(SEED)
    # Its own generator, so that the intervals above it in the summary are
    # the ones the summary had before on-time correctness was added.
    on_time_rng = random.Random(ON_TIME_SEED)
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
            "background_still_running": sum(bool(r["background_still_running"]) for r in sub),
            "pass_given_gold_in_wm": rate([r for r in recall if r["gold_in_wm"]], "passed"),
            "pass_given_gold_absent": rate([r for r in recall if not r["gold_in_wm"]], "passed"),
            "n_gold_in_wm": sum(r["gold_in_wm"] for r in recall),
            "n_gold_absent": sum(not r["gold_in_wm"] for r in recall),
            "path_ms": timing([r["path_ms"] for r in ok]),
            "llm_total_ms": timing([r["llm_total_ms"] for r in ok]),
            "recall_collect_ms": timing([r["recall_collect_ms"] for r in ok]),
            "blocking_ms": timing([r["blocking_ms"] for r in ok]),
            "offpath_recall_ms": timing([r["offpath_recall_ms"] for r in ok]),
            "voice": voice_summary(sub, on_time_rng),
            "by_class": {},
        }
        for cls in CLASSES:
            if cls == "asked-carry" and not carry:
                continue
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
        "| condition | errors | recall pass | asked-continuing | asked-shift | unprompted | "
        + ("asked-carry | " if carry else "")
        + "abstain (tool) | "
        "abstain (tool or template) | abstain (in words) | gold in WM | searched | path ms median / p90 |"
    )
    lines = [header, "|---|---|---|---|---|---|---|---|---|---|---|---|" + ("---|" if carry else "")]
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
                ]
                + ([pct(c["asked-carry"]["pass"])] if carry else [])
                + [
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
        lines += [
            "",
            (
                "| condition | on time to 10 s, recall cases | on time to 5 s, recall cases | "
                "on time to 10 s, all cases | correct answer started by 5 / 8 / 10 s | "
                "time to answer s median / p90 (correct recall trials) | dead air s median / p90 |"
            ),
            "|---|---|---|---|---|---|---|",
        ]
        for condition, v in voiced.items():
            by, answer, air = v["correct_by_s"], v["answer_ms"], v["dead_air_ms"]
            lines.append(
                "| "
                + " | ".join(
                    [
                        condition,
                        score(v["on_time_recall"]["10"]),
                        score(v["on_time_recall"]["5"]),
                        score(v["on_time_all"]["10"]),
                        " / ".join(f"{100 * by[str(t)]:.0f}%" for t in CORRECT_BY_S) if by else "–",
                        f"{answer['median'] / 1000:.1f} / {answer['p90'] / 1000:.1f}" if answer else "–",
                        f"{air['median'] / 1000:.1f} / {air['p90'] / 1000:.1f}" if air else "–",
                    ]
                )
                + " |"
            )
        steps = [i * CURVE_STEP_S for i in range(int(CURVE_END_S / CURVE_STEP_S) + 1)]
        with open(dest / "on_time_curve.csv", "w", newline="") as handle:
            writer = csv.writer(handle)
            writer.writerow(["condition", "t_s", "correct_by_t"])
            for condition in voiced:
                recall = [
                    r
                    for r in rows
                    if r["condition"] == condition and r["voice_outcome"] and r["class"] != "abstain"
                ]
                for t in steps:
                    writer.writerow([condition, t, round(correct_by(recall, t), 4)])
    (dest / "summary.md").write_text("\n".join(lines) + "\n")
    print("\n".join(lines))


if __name__ == "__main__":
    main()
