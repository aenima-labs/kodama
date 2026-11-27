#!/usr/bin/env python3
"""Search the pages a compile changed or added, to help read card facts.

    find_in_changed.py BEFORE_COMPILED AFTER_COMPILED LABEL=REGEX [...]
"""
import pathlib, re, sys


def changed(before, after):
    for path in sorted(after.rglob("*.md")):
        if path.name in ("index.md", "log.md"):
            continue
        old = before / path.relative_to(after)
        if old.exists() and old.read_bytes() == path.read_bytes():
            continue
        raw = path.read_text()
        m = re.match(r"^---\n.*?\n---\n?(.*)$", raw, re.S)
        yield path.relative_to(after).as_posix(), " ".join((m.group(1) if m else raw).split())


def main():
    before, after = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
    pages = list(changed(before, after))
    print(f"changed or new pages: {len(pages)}")
    for arg in sys.argv[3:]:
        label, pattern = arg.split("=", 1)
        print(f"--- {label}")
        for name, body in pages:
            for hit in re.findall(rf"[^.]{{0,60}}(?:{pattern})[^.]{{0,60}}", body, re.I)[:2]:
                print(f"  {name}: {hit.strip()}")


if __name__ == "__main__":
    main()
