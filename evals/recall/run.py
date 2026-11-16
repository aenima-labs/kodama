"""Run the async-recall pack against Kodama once per recall condition.

Each condition is one presence settings document (``models.recall``) on the
fixture presence ``donor-tessaly`` and one Circumstances run with its own
sealed bundle under ``<out>/<condition>/<run-id>/``. Every trial clones the
fixture memorome into a fresh eval presence with that settings document,
waits until the clone is embedded, plays the scripted lead-in, and sends the
final utterance.

  a-tool                    shipped behaviour: session brief + memorome tools
  b-backthought             recall.semantic snapshot only, never waits; no tools
  c-blocking                search on the reply path; no tools
  d-blocking-backthought    both recall contributions; no tools
  e-backthought-tool        snapshot plus the memorome tools
  a2-tool-bringup           eval-only: a-tool plus one sentence in the friend
                            role file telling the model it may search for and
                            bring up a memory unasked, as the recall conditions
                            are told. Needs --friend-version: the friend prompt
                            version written by recall/friend_bringup.py.

Needs the stack of evals/recall/docker-compose.yml and a local Ollama with
gemma4:e4b and nomic-embed-text.

  cd evals
  KODAMA_API_URL=http://127.0.0.1:18080 uv run python recall/run.py --out <dir>

With --voice the same conditions run on packs/kodama-async-recall-voice
(recall/voice_pack.py): each trial is a LiveKit voice session, the listener bot
of the stack's "voice" profile speaks the final utterance, and Kodama hears it
through its VAD, Whisper and end-of-turn check. See README.

With --clauses each condition also sets speech.clauses=on: Kodama streams
the reply and speaks its first sentence once that sentence has passed the
output checks. Without it the runner sets speech.clauses=off explicitly,
because a settings PUT keeps any value it does not name.
"""

from __future__ import annotations

import argparse
import asyncio
import hashlib
import json
import os
import shutil
import time
from datetime import UTC, datetime
from pathlib import Path

import httpx
from circumstances.artifacts import FileArtifactStore, verify_bundle
from circumstances.cli import _evaluator_registry
from circumstances.models import PluginDescriptor, RunPlan
from circumstances.pack import lint_pack, load_pack
from circumstances.runner import run_loaded_pack
from circumstances.selftest import run_pack_selftests
from stop_rule import GuardedSubject, StopRun

from circumstances_kodama.plugin import KodamaSubjectPlugin
from circumstances_kodama.voice import KodamaVoiceSubjectPlugin

EVALS = Path(__file__).resolve().parents[1]
PACK = EVALS / "packs" / "kodama-async-recall"
VOICE_PACK = EVALS / "packs" / "kodama-async-recall-voice"
FIXTURE = "donor-tessaly"
ON, OFF = "on", "off"
CONDITIONS: dict[str, dict[str, str]] = {
    "a-tool": {"backthought": OFF, "blocking": OFF, "tool": ON},
    "b-backthought": {"backthought": ON, "blocking": OFF, "tool": OFF},
    "c-blocking": {"backthought": OFF, "blocking": ON, "tool": OFF},
    "d-blocking-backthought": {"backthought": ON, "blocking": ON, "tool": OFF},
    "e-backthought-tool": {"backthought": ON, "blocking": OFF, "tool": ON},
    "a2-tool-bringup": {"backthought": OFF, "blocking": OFF, "tool": ON},
}
# Conditions that differ from another only in the friend role file. The
# settings document must pin the version given with --friend-version.
FRIEND_VARIANT_CONDITIONS = {"a2-tool-bringup"}


SAMPLING_PARAMETERS = ("temperature", "top_k", "top_p")


def ollama_sampling_defaults(parameters: str) -> dict[str, float]:
    """The sampling parameters in an Ollama /api/show ``parameters`` text."""
    defaults: dict[str, float] = {}
    for line in parameters.splitlines():
        fields = line.split()
        if len(fields) == 2 and fields[0] in SAMPLING_PARAMETERS:
            try:
                defaults[fields[0]] = float(fields[1])
            except ValueError:
                continue
    return defaults


def sampling_record(realtime: dict, model_defaults: dict[str, float] | None) -> dict:
    """How the main reply was sampled.

    Kodama treats a slot temperature of 0 as "not set" and then sends none,
    and its Ollama adapter never sends top_k or top_p. Whatever is not sent
    is the model's own default, which Ollama reports in /api/show.
    """
    sent = (
        {"temperature": realtime["temperature"]} if realtime.get("temperature") else {}
    )
    record: dict = {
        "provider": realtime.get("provider") or "ollama-local",
        "model": realtime["model"],
        "sent": sent,
    }
    if model_defaults is not None:
        record["model_defaults"] = model_defaults
        record["effective"] = {**model_defaults, **sent}
    return record


async def chat_sampling(realtime: dict, ollama_url: str) -> dict:
    defaults = None
    if (realtime.get("provider") or "ollama-local") == "ollama-local":
        async with httpx.AsyncClient(timeout=10) as client:
            response = await client.post(
                f"{ollama_url}/api/show", json={"model": realtime["model"]}
            )
            response.raise_for_status()
            defaults = ollama_sampling_defaults(response.json().get("parameters", ""))
    return sampling_record(realtime, defaults)


def canonical(value: object) -> bytes:
    """Byte format Circumstances uses for every JSON file it writes."""
    text = json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    return text.encode() + b"\n"


def scrub_bundle(bundle: Path, pack_ref: str) -> None:
    """Replace the absolute pack path in run.json and re-seal the bundle.

    Same procedure as src/scrub_paths.py of the paper repository: the path of
    the pack on the machine that ran it is the only local path in a bundle.
    """
    run_path = bundle / "run.json"
    raw = run_path.read_bytes()
    run = json.loads(raw)
    if canonical(run) != raw:
        raise SystemExit(f"{run_path}: not in canonical form, refusing to rewrite")
    lock = run.get("lock", {})
    if not Path(lock.get("pack_source", "")).is_absolute():
        return
    lock["pack_source"] = pack_ref
    run_path.write_bytes(canonical(run))
    seal_path = bundle / "seal.json"
    seal = json.loads(seal_path.read_text())
    seal["files"] = {
        p.relative_to(bundle).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
        for p in sorted(bundle.rglob("*"))
        if p.is_file() and p.name != "seal.json"
    }
    seal_path.write_bytes(canonical(seal))


def deploy_condition(
    api: str, eval_token: str, donor_token: str, recall: dict[str, str], speech: dict[str, str]
) -> dict:
    """Seed the fixture and write the condition's settings document.

    Returns the settings row. A trial that clones it freezes it, so the next
    condition's PUT opens a new draft and never edits this one.
    """
    with httpx.Client(base_url=api, timeout=120) as client:
        seeded = client.put(
            f"/v1/eval/fixtures/{FIXTURE}", headers={"Authorization": f"Bearer {eval_token}"}
        )
        seeded.raise_for_status()
        row = client.put(
            f"/v1/presences/{FIXTURE}/settings",
            headers={"Authorization": f"Bearer {donor_token}"},
            json={"recall": recall, "speech": speech},
        )
        if row.status_code >= 400:
            raise SystemExit(f"settings rejected: {row.status_code} {row.text}")
        return row.json()


async def run_condition(args: argparse.Namespace, condition: str) -> None:
    api = args.api.rstrip("/")
    recall = CONDITIONS[condition]
    speech = {"clauses": "on" if args.clauses else "off"}
    settings = deploy_condition(api, args.eval_token, args.donor_token, recall, speech)
    document = settings["document"]
    stored = document.get("models", {}).get("recall", {})
    if {key: stored.get(key) for key in recall} != recall:
        raise SystemExit(f"{condition}: settings document has recall={stored}, wanted {recall}")
    stored_speech = document.get("models", {}).get("speech", {})
    if stored_speech.get("clauses") != speech["clauses"]:
        raise SystemExit(f"{condition}: settings document has speech={stored_speech}, wanted {speech}")
    friend_version = document.get("prompts", {}).get("friend")
    if condition in FRIEND_VARIANT_CONDITIONS and not args.friend_version:
        raise SystemExit(f"{condition}: needs --friend-version (recall/friend_bringup.py)")
    if args.friend_version and friend_version != args.friend_version:
        raise SystemExit(
            f"{condition}: settings document pins friend v{friend_version}, wanted v{args.friend_version}"
        )
    realtime = document["models"]["realtime"]
    sampling = await chat_sampling(realtime, args.ollama)

    # Span dumps per trial, beside the bundles (the seal covers the bundle only).
    traces_path = Path(args.out) / "telemetry" / f"{condition}.kodama-traces.jsonl"
    traces_path.unlink(missing_ok=True)

    pack_dir = VOICE_PACK if args.voice else PACK
    pack_ref = f"evals/packs/{pack_dir.name}"
    pack = load_pack(pack_dir)
    if args.trials:
        # The runner takes the larger of the plan's repetitions and a case's
        # own trials, so a smaller count has to be set on the cases. The pack
        # files stored in the bundle keep the pack's own count; condition.json
        # records the one used.
        for case_id, case in list(pack.cases.items()):
            pack.cases[case_id] = case.model_copy(update={"trials": args.trials})
    if args.voice:
        stt, tts = document["models"]["stt"], document["models"]["tts"]
        subject = KodamaVoiceSubjectPlugin(
            pack_root=pack.root,
            listener_url=args.listener,
            dtx=args.dtx,
            api_url=api,
            token=args.eval_token,
            settings_id=settings["id"],
            descriptor=PluginDescriptor(
                id=(
                    f"kodama.recall.voice{'-dtx' if args.dtx else ''}"
                    f"{'-clauses' if args.clauses else ''}.{condition}"
                ),
                version="1",
                capabilities=list(KodamaVoiceSubjectPlugin.descriptor.capabilities),
                models={
                    "chat": realtime["model"],
                    "embed": args.embed_model,
                    "stt": f"{stt['provider']}:{stt['model']}",
                    "tts": f"{tts['provider']}:{tts['voice']}",
                },
            ),
            draft_as_observation=True,
        )
    else:
        subject = KodamaSubjectPlugin(
            api_url=api,
            token=args.eval_token,
            settings_id=settings["id"],
            descriptor=PluginDescriptor(
                id=f"kodama.recall.{condition}",
                version="1",
                capabilities=list(KodamaSubjectPlugin.descriptor.capabilities),
                models={"chat": realtime["model"], "embed": args.embed_model},
            ),
            draft_as_observation=True,
            traces_path=traces_path,
        )
    registry = _evaluator_registry()
    warnings = lint_pack(pack, subject_capabilities=set(subject.descriptor.capabilities))
    failures = await run_pack_selftests(pack, registry)
    if warnings or failures:
        raise SystemExit(f"pack is not clean: {warnings + failures}")

    started = time.time()
    started_at = datetime.now(UTC).isoformat(timespec="seconds")
    summary = await run_loaded_pack(
        pack,
        RunPlan(
            pack_ref=pack_ref,
            case_ids=args.case,
            subject=subject.descriptor.id,
            repetitions=1,
            concurrency=1,
            timeout_s=args.timeout,
            retention="artifacts",
        ),
        subject=GuardedSubject(subject, args.stop_after),
        evaluators=registry,
    )
    target = Path(args.out) / condition
    if target.exists():
        shutil.rmtree(target)
    files = {
        p.relative_to(pack.root).as_posix(): p.read_bytes()
        for p in pack.root.rglob("*")
        if p.is_file()
    }
    bundle = FileArtifactStore(target).persist(summary, pack_files=files)
    scrub_bundle(bundle, pack_ref)
    problems = verify_bundle(bundle)
    passed = sum(result.passed for result in summary.results)
    record = {
        "condition": condition,
        "mode": "voice" if args.voice else "text",
        **({"dtx": args.dtx} if args.voice else {}),
        "recall": recall,
        "speech": speech,
        "sampling": sampling,
        "settings_id": settings["id"],
        "settings_document": document,
        "friend_prompt_version": friend_version,
        "started_at": started_at,
        "finished_at": datetime.now(UTC).isoformat(timespec="seconds"),
        "seconds": round(time.time() - started),
        "trials": len(summary.results),
        "trials_per_case": args.trials or "pack",
        "stop_after": args.stop_after,
        "passed": passed,
        "bundle": bundle.name,
        "seal_problems": problems,
        "backend_commit": args.backend_commit,
        "api": api,
    }
    # Beside the bundle, not inside it: the seal covers the bundle only.
    (target / "condition.json").write_text(json.dumps(record, indent=2) + "\n")
    print(json.dumps({k: v for k, v in record.items() if k != "settings_document"}), flush=True)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--conditions", nargs="*", default=list(CONDITIONS), choices=list(CONDITIONS))
    parser.add_argument("--case", action="append", help="run only this case id (repeatable)")
    parser.add_argument("--out", required=True)
    parser.add_argument("--api", default=os.environ.get("KODAMA_API_URL", "http://127.0.0.1:18080"))
    parser.add_argument("--eval-token", default=os.environ.get("KODAMA_EVAL_TOKEN", "dev-eval-token"))
    parser.add_argument("--donor-token", default=os.environ.get("KODAMA_DONOR_TOKEN", "dev-donor-token"))
    parser.add_argument("--embed-model", default="nomic-embed-text")
    parser.add_argument(
        "--ollama",
        default=os.environ.get("OLLAMA_URL", "http://127.0.0.1:11434"),
        help="Ollama on the host, asked for the chat model's default sampling",
    )
    parser.add_argument("--timeout", type=float, default=180)
    parser.add_argument(
        "--trials",
        type=int,
        default=0,
        help="trials per case instead of the pack's own count (0 keeps the pack's)",
    )
    parser.add_argument(
        "--stop-after",
        type=int,
        default=3,
        help="end the run after this many trials in a row fail or time out (0: never)",
    )
    parser.add_argument("--backend-commit", default="")
    parser.add_argument(
        "--friend-version",
        type=int,
        default=0,
        help="the friend prompt version the settings document must pin (needed by a2-tool-bringup)",
    )
    parser.add_argument("--voice", action="store_true", help="spoken trials (voice pack + listener bot)")
    parser.add_argument("--listener", default="http://127.0.0.1:18090", help="listener bot URL")
    parser.add_argument(
        "--dtx",
        action="store_true",
        help="voice: publish the bot's microphone with Opus DTX, as a default LiveKit client does",
    )
    parser.add_argument(
        "--clauses",
        action="store_true",
        help="voice: speak the reply's first sentence once it has passed the output checks",
    )
    args = parser.parse_args()
    if args.clauses and not args.voice:
        parser.error("--clauses needs --voice: text mode has no speech")
    for condition in args.conditions:
        try:
            asyncio.run(run_condition(args, condition))
        except StopRun as stop:
            # No bundle for this condition, and no later condition starts.
            print(
                json.dumps(
                    {
                        "condition": condition,
                        "stopped": str(stop),
                        "at": datetime.now(UTC).isoformat(timespec="seconds"),
                    }
                ),
                flush=True,
            )
            raise SystemExit(3) from None


if __name__ == "__main__":
    main()
