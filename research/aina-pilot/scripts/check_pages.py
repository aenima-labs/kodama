#!/usr/bin/env python3
"""Count the pages of a compiled memorome by folder and check their frontmatter.

    uv run python research/aina-pilot/scripts/check_pages.py PRESENCE_DIR [--json]

PRESENCE_DIR holds compiled/ and raw/. index.md and log.md are navigation and
are not counted. A page's frontmatter is valid when it parses and follows
SCHEMA.md: title, a known status, a known importance, an asserted date, at
least one source that exists under raw/, and links whose kind is known and
whose target page exists. An empty body is reported separately.
"""
import argparse, collections, json, pathlib, re, sys

import yaml

STATUS = {"unverified", "verified", "inferred", "superseded"}
IMPORTANCE = {"low", "medium", "high"}
KINDS = set("before after during led_to because_of part_of turning_point_for contrasts_with about mentions same_as "
            "recalled_with reminds_of supersedes contradicts".split())

def check(root):
    root = pathlib.Path(root)
    pages, by_folder = [], collections.Counter()
    for path in sorted((root / "compiled").rglob("*.md")):
        rel = path.relative_to(root).as_posix()
        if path.name in ("index.md", "log.md") or rel.startswith("compiled/kodama/"):
            continue
        folder = rel.split("/")[1] if rel.count("/") > 1 else "(top)"
        by_folder[folder] += 1
        raw = path.read_text()
        problems, meta, body = [], {}, raw
        m = re.match(r"^---\n(.*?)\n---\n?(.*)$", raw, re.S)
        if not m:
            problems.append("no frontmatter")
        else:
            body = m.group(2)
            try:
                meta = yaml.safe_load(m.group(1)) or {}
            except yaml.YAMLError as e:
                problems.append(f"frontmatter does not parse: {str(e)[:60]}")
        if meta:
            if not meta.get("title"):
                problems.append("no title")
            if meta.get("status") not in STATUS:
                problems.append(f"status {meta.get('status')!r}")
            if folder != "voids" and meta.get("importance") not in IMPORTANCE and folder not in ("synthesis", "voice"):
                problems.append(f"importance {meta.get('importance')!r}")
            if folder in ("entities", "events", "themes") and not meta.get("asserted"):
                problems.append("no asserted date")
            sources = meta.get("sources") or []
            if not sources:
                problems.append("no sources")
            for s in sources:
                if isinstance(s, str) and s.startswith("raw/") and not (root / s).exists():
                    problems.append(f"source missing on disk: {s}")
                elif not (isinstance(s, str) and (s.startswith("raw/") or s == "onboarding_facts")):
                    problems.append(f"source is not a raw path: {s!r}")
            for link in meta.get("links") or []:
                if not isinstance(link, dict) or "to" not in link:
                    problems.append(f"link without target: {link!r}"[:80]); continue
                if link.get("kind") not in KINDS:
                    problems.append(f"link kind {link.get('kind')!r}")
                if not (root / str(link["to"])).exists():
                    problems.append(f"link to missing page: {link['to']}")
            if "refs" in meta:
                problems.append("uses refs:")
        words = len(body.split())
        if re.match(r"\s*(#[^\n]*\n\s*)?---\s*\n\s*title:", body):
            problems.append("a second frontmatter block inside the body")
        pages.append({"path": rel, "words": words, "links": len(meta.get("links") or []), "empty_body": words < 15,
                      "md_links": len(re.findall(r"\]\((?!http)[^)]+\.md\)", body)), "problems": problems})
    return {"root": str(root), "pages": len(pages), "by_folder": dict(sorted(by_folder.items())),
            "words": sum(p["words"] for p in pages), "valid_frontmatter": sum(not p["problems"] for p in pages),
            "empty_body": sum(p["empty_body"] for p in pages), "typed_links": sum(p["links"] for p in pages),
            "markdown_links": sum(p["md_links"] for p in pages), "detail": pages}

def main():
    ap = argparse.ArgumentParser(); ap.add_argument("root"); ap.add_argument("--json", action="store_true")
    a = ap.parse_args()
    rep = check(a.root)
    if a.json:
        print(json.dumps(rep, ensure_ascii=False)); return
    print(f"{rep['pages']} pages {rep['by_folder']}  {rep['words']} words  valid frontmatter {rep['valid_frontmatter']}/{rep['pages']}"
          f"  empty bodies {rep['empty_body']}  typed links {rep['typed_links']}  markdown links {rep['markdown_links']}")
    for p in rep["detail"]:
        flag = "ok " if not p["problems"] and not p["empty_body"] else "BAD"
        print(f"  {flag} {p['path']:62s} {p['words']:5d}w  " + "; ".join((["EMPTY BODY"] if p["empty_body"] else []) + p["problems"]))

if __name__ == "__main__":
    main()
