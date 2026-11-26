#!/usr/bin/env python3
"""Check a generated sitting against its episode card.

    uv run python research/aina-pilot/scripts/check_sitting.py CARD.yaml SITTING.md [--json]

Passes when the form is right (header, only Interviewer/Aina paragraphs), the
length is at least MIN_WORDS, and every card fact is found in what Aina says
(each fact carries regular expressions that must all match). It also lists what
needs a human eye for the canon: years, numbers and capitalised names that are
in neither the card nor the canon brief. Those do not fail the check by
themselves; a contradiction found by reading does.
"""
import argparse, json, pathlib, re, sys

import yaml

HERE = pathlib.Path(__file__).resolve().parent
MIN_WORDS = 2000
NUMBER_WORDS = ("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen "
                "eighteen nineteen twenty thirty forty fifty sixty seventy eighty ninety hundred thousand").split()
COMMON_CAPS = set("""I The A An And But So He She It We They You My His Her Our Their That This Those These Then There
Not No Yes If When What Who Why How Where Because Every Everybody Nobody Somebody Everything Nothing Something One Two Three
Four Five Six Seven Eight Nine Ten Eleven Twelve First Second Third Now Later Before After For In On At Of To From With
Without All Some Just Only Even Still Also Or Is Was Were Are Do Did Does Had Has Have Would Could Should Will Can May
Monday Tuesday Wednesday Thursday Friday Saturday Sunday January February March April May June July August September
October November December Christmas Midsummer Finnish Finland Swedish Sweden Nordic Baltics Interviewer Mother Mum Father
People Most Many Each Both Another Other Others Here Today Tomorrow Yesterday Always Never Once Twice Perhaps Maybe Well
Oh Ah Let Tell Thank Thanks Good Like As By Up Down Out Over Into Until While Since Though Than Too Very Much More Less
Which Whose Whom Your Mine Yours Me Him Them Us Its Am Be Been Being Get Got Go Went Come Came Say Said Says Look Looked
Take Took Make Made Put Keep Kept Give Gave See Saw Know Knew Think Thought Want Wanted Need Needed Ask Asked Write Wrote
Imagine Remember Listen Call Called Walk Walked Sit Sat Stand Stood Thirty Forty Fifty Sixty Seventy Twenty Half Years
Things Time Again Mrs Mr Oy State Railways Europe God""".split())

def load(card_path, sitting_path):
    card = yaml.safe_load(open(card_path))
    text = pathlib.Path(sitting_path).read_text()
    head, _, body = text.partition("\n---\n")
    paras = [p.strip() for p in re.split(r"\n\s*\n", body.strip()) if p.strip()]
    return card, head, paras

def check(card_path, sitting_path):
    card, head, paras = load(card_path, sitting_path)
    canon = (HERE / "canon_brief.md").read_text()
    known = canon + "\n" + yaml.safe_dump(card, allow_unicode=True)
    rep = {"card": card["id"], "file": str(sitting_path), "problems": []}

    bad_form = [p[:60] for p in paras if not re.match(r"^\*\*(Interviewer|Aina):\*\* \S", p)]
    if not head.startswith("# Interview session") or "**Date:**" not in head:
        rep["problems"].append("header missing or malformed")
    if bad_form:
        rep["problems"].append(f"{len(bad_form)} paragraph(s) not in **Speaker:** form: {bad_form[:3]}")
    aina = "\n".join(p for p in paras if p.startswith("**Aina:**"))
    rep["words"] = sum(len(p.split()) for p in paras)
    rep["aina_words"] = len(aina.split())
    rep["turns"] = len(paras)
    if rep["words"] < MIN_WORDS:
        rep["problems"].append(f"too short: {rep['words']} words")
    order = [p.split(":**")[0] for p in paras]
    if any(a == b for a, b in zip(order, order[1:])):
        rep["problems"].append("speakers do not alternate")

    flat = aina.replace("’", "'").replace("‘", "'").replace("“", '"').replace("”", '"')
    missing = []
    for f in card["facts"]:
        if not all(re.search(pat, flat, re.I) for pat in f["check"]):
            missing.append(f["id"])
    rep["facts"] = len(card["facts"])
    rep["facts_missing"] = missing
    if missing:
        rep["problems"].append("facts missing: " + ", ".join(missing))

    # For the reader: what the model brought in that is in neither card nor canon.
    body = "\n".join(paras)
    years = sorted({y for y in re.findall(r"\b(1[89]\d\d|20\d\d)\b", body) if y not in known})
    numbers = sorted({n for n in re.findall(r"\b\d[\d,.]*\b", body) if n not in known and not re.fullmatch(r"(1[89]|20)\d\d", n)})
    names = {}
    for m in re.finditer(r"(?<![.!?:*\"“] )(?<!^)\b([A-ZÅÄÖ][a-zåäö]{2,})\b", body, re.M):
        w = m.group(1)
        if w not in COMMON_CAPS and w not in known:
            names[w] = names.get(w, 0) + 1
    rep["review"] = {"years_not_in_card_or_canon": years, "numbers_not_in_card_or_canon": numbers,
                     "capitalised_words_not_in_card_or_canon": dict(sorted(names.items()))}
    rep["pass"] = not rep["problems"]
    return rep

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("card"); ap.add_argument("sitting"); ap.add_argument("--json", action="store_true")
    a = ap.parse_args()
    rep = check(a.card, a.sitting)
    if a.json:
        print(json.dumps(rep, ensure_ascii=False))
    else:
        print(("PASS" if rep["pass"] else "FAIL"), rep["card"], f"{rep['words']} words, {rep['turns']} turns,",
              f"{rep['facts'] - len(rep['facts_missing'])}/{rep['facts']} facts")
        for p in rep["problems"]:
            print("  -", p)
        print("  review:", json.dumps(rep["review"], ensure_ascii=False))
    sys.exit(0 if rep["pass"] else 1)

if __name__ == "__main__":
    main()
