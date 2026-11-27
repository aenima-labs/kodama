#!/usr/bin/env python3
"""Compare compiled memoromes side by side: pages by folder, frontmatter, facts kept.

    baseline_table.py LABEL=PRESENCE_DIR [LABEL=PRESENCE_DIR ...]
"""
import collections, pathlib, sys

import yaml

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import check_facts, check_pages  # noqa: E402

FACTS = HERE.parent / "baseline/reference_facts.yaml"
FOLDERS = ["entities", "events", "themes", "voids", "voice", "synthesis", "(top)"]

def main():
    runs = [a.split("=", 1) for a in sys.argv[1:]]
    src = {f["id"]: f["src"] for f in yaml.safe_load(open(FACTS))}
    cols, kept_ids = [], {}
    for label, root in runs:
        p = check_pages.check(root)
        f = check_facts.check(FACTS, root)
        kept = {r["id"] for r in f if r["pages"]}
        kept_ids[label] = kept
        by_src = collections.Counter(src[i] for i in kept)
        cols.append((label, p, kept, by_src, len(f)))
    print("| | " + " | ".join(c[0] for c in cols) + " |")
    print("|---|" + "--:|" * len(cols))
    def row(name, fn):
        print(f"| {name} | " + " | ".join(str(fn(c)) for c in cols) + " |")
    row("pages", lambda c: c[1]["pages"])
    for folder in FOLDERS:
        if any(c[1]["by_folder"].get(folder) for c in cols):
            row(f"  {folder}/", lambda c: c[1]["by_folder"].get(folder, 0))
    row("words in page bodies", lambda c: c[1]["words"])
    row("pages with valid frontmatter", lambda c: f"{c[1]['valid_frontmatter']}/{c[1]['pages']}")
    row("pages with an empty body", lambda c: c[1]["empty_body"])
    row("typed links (frontmatter)", lambda c: c[1]["typed_links"])
    row("markdown links in bodies", lambda c: c[1]["markdown_links"])
    row("reference facts kept", lambda c: f"{len(c[2])}/{c[4]}")
    total = collections.Counter(src.values())
    for s in sorted(total):
        row(f"  from {s}", lambda c: f"{c[3].get(s, 0)}/{total[s]}")
    print()
    for label, _ in runs:
        missing = sorted(set(src) - kept_ids[label])
        print(f"{label} misses: {' '.join(missing) or '-'}")

if __name__ == "__main__":
    main()
