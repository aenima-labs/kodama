"""Filesystem wiki helpers: clone snapshot, search, read."""

from __future__ import annotations

import re
import shutil
import tempfile
from pathlib import Path


def clone_wiki(snapshot: Path) -> Path:
    """Copy wiki snapshot into a fresh temp workspace; return workspace root."""
    if not snapshot.exists():
        raise FileNotFoundError(f"wiki snapshot not found: {snapshot}")
    dest = Path(tempfile.mkdtemp(prefix="kodama-eval-wiki-"))
    # Snapshot may be donor root (contains wiki/) or the wiki/ dir itself.
    if (snapshot / "wiki").is_dir():
        shutil.copytree(snapshot / "wiki", dest / "wiki")
        if (snapshot / "SCHEMA.md").exists():
            shutil.copy2(snapshot / "SCHEMA.md", dest / "SCHEMA.md")
    else:
        shutil.copytree(snapshot, dest / "wiki")
    return dest


def cleanup_wiki(workspace: Path) -> None:
    shutil.rmtree(workspace, ignore_errors=True)


def wiki_root(workspace: Path) -> Path:
    w = workspace / "wiki"
    return w if w.is_dir() else workspace


def list_pages(workspace: Path) -> list[str]:
    root = wiki_root(workspace)
    pages: list[str] = []
    for p in sorted(root.rglob("*.md")):
        rel = p.relative_to(workspace).as_posix()
        pages.append(rel)
    return pages


def read_page(workspace: Path, path: str) -> str:
    root = workspace
    candidate = root / path
    if not candidate.exists():
        # try under wiki/
        alt = wiki_root(workspace) / path.removeprefix("wiki/")
        candidate = alt
    if not candidate.exists():
        # fuzzy: match by filename
        name = Path(path).name
        for p in wiki_root(workspace).rglob(name):
            return p.read_text(encoding="utf-8")
        raise FileNotFoundError(f"wiki page not found: {path}")
    return candidate.read_text(encoding="utf-8")


def search_pages(workspace: Path, query: str, k: int = 5) -> list[dict[str, str]]:
    """Naive keyword search over markdown pages (no embeddings)."""
    tokens = [t.lower() for t in re.findall(r"[a-zA-Z0-9åäöÅÄÖéüÜ-]{2,}", query)]
    if not tokens:
        return []
    scored: list[tuple[int, str, str]] = []
    root = wiki_root(workspace)
    for p in root.rglob("*.md"):
        text = p.read_text(encoding="utf-8")
        low = text.lower()
        score = sum(low.count(t) for t in tokens)
        # title/path boost
        path_l = p.as_posix().lower()
        score += sum(3 for t in tokens if t in path_l)
        if score > 0:
            rel = p.relative_to(workspace).as_posix()
            snippet = text.strip().replace("\n", " ")[:240]
            scored.append((score, rel, snippet))
    scored.sort(key=lambda x: (-x[0], x[1]))
    return [{"path": path, "snippet": snip} for _, path, snip in scored[:k]]
