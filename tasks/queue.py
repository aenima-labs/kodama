"""Queue inspection tasks.

uv run inv queue.dlq    # inspect dead-letter queues
"""

from tasks.memorome import dlq

__all__ = ["dlq"]
