#!/usr/bin/env python3
"""Check the long-page corpus and its questions (kodama#258).

    python3 research/page-chunking/donor-ros/check.py [questions.json ...]

Without arguments it checks ../questions-long.json. For every question, the
answer must occur exactly once in its target page's body (front matter
removed, as the indexer stores it) and in no other page. The answer's place is
its start offset in characters over the body's length: the first third is
"start", the second "middle", the last "end". With --fix the position field
is rewritten from the text; without it a recorded position that disagrees is
an error.
"""
import glob
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
COMPILED = os.path.join(HERE, "compiled")


def body_of(raw):
    if raw.startswith("---\n"):
        end = raw.find("\n---\n", 4)
        if end >= 0:
            return raw[end + 5:]
    return raw


def pages():
    out = {}
    for p in sorted(glob.glob(os.path.join(COMPILED, "**", "*.md"), recursive=True)):
        rel = os.path.relpath(p, COMPILED)
        out[rel] = body_of(open(p, encoding="utf-8").read())
    return out


def position(body, answer):
    i = body.find(answer)
    frac = i / len(body)
    return ("start" if frac < 1 / 3 else "middle" if frac < 2 / 3 else "end"), round(frac, 3)


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    fix = "--fix" in sys.argv
    files = args or [os.path.join(HERE, "..", "questions-long.json")]
    ps = pages()
    errors = 0
    for name, body in ps.items():
        h2 = len(re.findall(r"^## ", body, re.M))
        if len(body) < 3500 or h2 < 4:
            print(f"PAGE {name}: {len(body)} chars, {h2} H2 sections (need >= 3500 and >= 4)")
            errors += 1
    for f in files:
        qs = json.load(open(f, encoding="utf-8"))
        per = {}
        for q in qs:
            t, a = q["target"], q.get("answer", "")
            tag = f"{os.path.basename(f)} {q.get('id', '')} {t}: {q['en'][:60]!r}"
            if t not in ps:
                print("NO PAGE", tag)
                errors += 1
                continue
            n = ps[t].count(a) if a else 0
            if n != 1:
                print(f"ANSWER x{n} in target", tag, repr(a))
                errors += 1
                continue
            others = [o for o, b in ps.items() if o != t and a in b]
            if others:
                print("ANSWER also in", others, tag, repr(a))
                errors += 1
            pos, frac = position(ps[t], a)
            if fix:
                q["position"] = pos
                q["offset"] = frac
            elif q.get("position") != pos:
                print(f"POSITION recorded {q.get('position')} but answer is at {frac} ({pos})", tag)
                errors += 1
            per.setdefault(t, {"start": 0, "middle": 0, "end": 0})[pos] += 1
        for t, c in sorted(per.items()):
            print(f"{t:55s} start {c['start']} middle {c['middle']} end {c['end']}")
        tot = {k: sum(c[k] for c in per.values()) for k in ("start", "middle", "end")}
        print(f"{os.path.basename(f)}: {len(qs)} questions, {tot}")
        if fix:
            with open(f, "w", encoding="utf-8") as out:
                out.write("[\n" + ",\n".join("  " + json.dumps(q, ensure_ascii=False) for q in qs) + "\n]\n")
    print(f"{len(ps)} pages, {errors} errors")
    sys.exit(1 if errors else 0)


if __name__ == "__main__":
    main()
