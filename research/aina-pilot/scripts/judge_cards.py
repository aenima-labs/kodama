#!/usr/bin/env python3
"""For each episode card: which of its facts reached the compiled pages, and where.

    judge_cards.py PRESENCE_DIR [--before STARTER_DIR] [--json]

A fact is looked for in entities/, events/ and themes/ ("the filing pages");
synthesis, voice and voids are listed apart. A fact found by no expression may
still be there in other words, so a miss is a pointer for reading, not a verdict.
With --before, the reference facts of the starter are checked in both trees, to
show what a later pass overwrote.
"""
import argparse, json, pathlib, sys

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import check_facts  # noqa: E402

FILING = {"entities", "events", "themes"}

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("root"); ap.add_argument("--before"); ap.add_argument("--json", action="store_true")
    a = ap.parse_args()
    out = {"cards": [], "starter_facts_lost": []}
    for card in sorted((HERE.parent / "cards").glob("*.yaml")):
        filed = check_facts.check(card, a.root, FILING)
        anywhere = check_facts.check(card, a.root)
        out["cards"].append({"card": card.stem, "facts": [
            {"id": f["id"], "filing_pages": f["pages"], "other_pages": [p for p in g["pages"] if p not in f["pages"]]}
            for f, g in zip(filed, anywhere)]})
    if a.before:
        ref = HERE.parent / "baseline/reference_facts.yaml"
        old = {r["id"]: r for r in check_facts.check(ref, a.before)}
        for r in check_facts.check(ref, a.root):
            if old[r["id"]]["pages"] and not r["pages"]:
                out["starter_facts_lost"].append({"id": r["id"], "text": r["text"], "was_on": old[r["id"]]["pages"]})
    if a.json:
        print(json.dumps(out, ensure_ascii=False, indent=1)); return
    tot = found = one = many = 0
    for c in out["cards"]:
        fs = c["facts"]
        f_found = sum(bool(f["filing_pages"]) for f in fs)
        f_one = sum(len(f["filing_pages"]) == 1 for f in fs)
        f_many = sum(len(f["filing_pages"]) > 1 for f in fs)
        tot += len(fs); found += f_found; one += f_one; many += f_many
        print(f"{c['card']}: {f_found}/{len(fs)} on filing pages ({f_one} on one page, {f_many} on several)")
        for f in fs:
            short = [p.replace("compiled/", "") for p in f["filing_pages"]]
            extra = [p.replace("compiled/", "") for p in f["other_pages"]]
            print(f"    {f['id']:8s} {short or 'MISS'}" + (f"  also {extra}" if extra else ""))
    print(f"TOTAL {found}/{tot} on filing pages; {one} on exactly one, {many} on several")
    if a.before:
        print(f"starter facts no longer anywhere: {len(out['starter_facts_lost'])}")
        for r in out["starter_facts_lost"]:
            print(f"    {r['id']} {r['text'][:90]}  (was on {[p.replace('compiled/', '') for p in r['was_on']]})")

if __name__ == "__main__":
    main()
