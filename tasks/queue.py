"""Queue inspection tasks.

uv run inv queue.dlq    # inspect dead-letter queues
"""

from tasks.wiki import dlq

__all__ = ["dlq"]
