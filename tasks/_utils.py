"""Shared helpers for invoke task modules."""

import shutil
import sys

RESET = "\x1b[0m"
RED   = "\x1b[31;20m"
BLUE  = "\x1b[0;34m"
GREEN = "\x1b[0;32m"


def check_prerequisites(tools: list[str]) -> None:
    """Abort with a clear message if any required tool is missing."""
    missing = [t for t in tools if shutil.which(t) is None]
    if missing:
        sys.exit(f"{RED}Missing required tools: {', '.join(missing)}{RESET}")


def header(c, msg: str) -> None:
    c.run(f'echo "\n{BLUE}{msg}{RESET}"')


def success(c, msg: str) -> None:
    c.run(f'echo "\n{GREEN}{msg}{RESET}"')


def info(c, msg: str) -> None:
    c.run(f'echo "{msg}"')


def error(msg: str) -> None:
    sys.exit(f"{RED}{msg}{RESET}")
