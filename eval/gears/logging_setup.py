"""Loguru setup for the eval harness."""

from __future__ import annotations

import os
import sys
from pathlib import Path

from loguru import logger

_stderr_id: int | None = None
_level: str = "INFO"


def setup_logging(
    level: str | None = None,
    *,
    log_file: Path | None = None,
) -> None:
    """Configure stderr sink; optionally add a per-run file sink.

    Calling again with only ``log_file`` keeps the current stderr level.
    """
    global _stderr_id, _level

    if level is not None:
        _level = level.upper()
    elif _stderr_id is None:
        _level = (os.getenv("EVAL_LOG_LEVEL") or "INFO").upper()

    if _stderr_id is not None:
        try:
            logger.remove(_stderr_id)
        except ValueError:
            pass
    else:
        logger.remove()

    _stderr_id = logger.add(
        sys.stderr,
        level=_level,
        format=(
            "<green>{time:HH:mm:ss}</green> | "
            "<level>{level: <8}</level> | "
            "<cyan>{name}</cyan>:<cyan>{function}</cyan> - "
            "<level>{message}</level>"
        ),
        colorize=True,
        enqueue=False,
    )

    if log_file is not None:
        log_file.parent.mkdir(parents=True, exist_ok=True)
        logger.add(
            log_file,
            level="DEBUG",
            format=(
                "{time:YYYY-MM-DD HH:mm:ss.SSS} | {level: <8} | "
                "{name}:{function}:{line} - {message}"
            ),
            enqueue=True,
        )

    logger.debug("logging ready level={} file={}", _level, log_file)


__all__ = ["logger", "setup_logging"]
