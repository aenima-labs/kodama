"""CLI: python -m gears.cli …"""

from __future__ import annotations

import argparse
import asyncio
import sys
from pathlib import Path

from gears import runner
from gears.logging_setup import logger, setup_logging
from gears.model_config import PROVIDERS


def main(argv: list[str] | None = None) -> None:
    parser = argparse.ArgumentParser(prog="kodama-eval")
    parser.add_argument(
        "--log-level",
        default=None,
        help="DEBUG|INFO|WARNING|ERROR (default: EVAL_LOG_LEVEL or INFO)",
    )
    sub = parser.add_subparsers(dest="cmd", required=True)

    run_p = sub.add_parser("run", help="Run fixture pack")
    run_p.add_argument(
        "--mode",
        choices=("offline", "live", "livekit"),
        default="offline",
        help="offline=PydanticAI scripted; live=cloud LLM stand-in; livekit=Go agent over LiveKit",
    )
    run_p.add_argument(
        "--provider",
        choices=sorted(PROVIDERS),
        default=None,
        help="Live provider (default: EVAL_PROVIDER or anthropic)",
    )
    run_p.add_argument(
        "--model",
        default=None,
        help="Model id or provider:model (default: EVAL_MODEL)",
    )
    run_p.add_argument("--fixtures", type=Path, default=None)
    run_p.add_argument(
        "--preserve",
        action="store_true",
        help="Keep kind=eval trial presence after livekit runs (EVAL_PRESERVE=1)",
    )

    sub.add_parser("transcripts", help="Print failing transcripts from latest run")
    t_p = sub.add_parser("show", help="Print failing transcripts for a run id")
    t_p.add_argument("run_id")

    args = parser.parse_args(argv)
    setup_logging(args.log_level)

    if args.cmd == "run":
        run_id, results = asyncio.run(
            runner.run_pack(
                mode=args.mode,
                fixtures_dir=args.fixtures,
                model_id=args.model,
                provider=args.provider,
                preserve=getattr(args, "preserve", False),
            )
        )
        out = runner.persist_results(run_id, results)
        n_pass = sum(1 for r in results if r.passed)
        logger.info(
            "run complete id={} passed={}/{} out={}",
            run_id,
            n_pass,
            len(results),
            out,
        )
        sys.exit(0 if n_pass == len(results) else 1)

    if args.cmd == "transcripts":
        sys.exit(runner.print_failures())

    if args.cmd == "show":
        d = runner.RESULTS_DIR / args.run_id
        sys.exit(runner.print_failures(d))


if __name__ == "__main__":
    main()
