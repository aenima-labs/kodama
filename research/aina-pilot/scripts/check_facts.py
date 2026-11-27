#!/usr/bin/env python3
"""Which facts of a checklist are found in a compiled memorome, and on which pages.

    check_facts.py FACTS.yaml PRESENCE_DIR [--json] [--folders entities,events,...]

FACTS.yaml is a list of {id, text, check: [regex...]} or an episode card with a
"facts" list. A fact is found on a page when all its expressions match that
page's text. index.md, log.md and compiled/kodama/ are left out.
"""
import argparse, json, pathlib, re, sys

import yaml

def pages(root):
    root = pathlib.Path(root)
    for path in sorted((root / "compiled").rglob("*.md")):
        rel = path.relative_to(root).as_posix()
        if path.name in ("index.md", "log.md") or rel.startswith("compiled/kodama/"):
            continue
        text = path.read_text().replace("’", "'").replace("‘", "'").replace("“", '"').replace("”", '"')
        yield rel, " ".join(text.split())

def check(facts_path, root, folders=None):
    data = yaml.safe_load(open(facts_path))
    facts = data["facts"] if isinstance(data, dict) else data
    pp = [(rel, t) for rel, t in pages(root) if not folders or rel.split("/")[1] in folders]
    out = []
    for f in facts:
        where = [rel for rel, text in pp if all(re.search(p, text, re.I) for p in f["check"])]
        out.append({"id": f["id"], "text": f["text"], "pages": where})
    return out

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("facts"); ap.add_argument("root"); ap.add_argument("--json", action="store_true")
    ap.add_argument("--folders", default="")
    a = ap.parse_args()
    res = check(a.facts, a.root, set(a.folders.split(",")) if a.folders else None)
    if a.json:
        print(json.dumps(res, ensure_ascii=False)); return
    kept = sum(bool(r["pages"]) for r in res)
    print(f"{kept}/{len(res)} facts found")
    for r in res:
        mark = "ok  " if r["pages"] else "MISS"
        print(f"  {mark} {r['id']}  {r['text'][:80]}  {[p.replace('compiled/', '') for p in r['pages']]}")

if __name__ == "__main__":
    main()
