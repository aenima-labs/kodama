"""Per-question diagnosis of the hybrid fusion bench (fusionbench_test.go output).

    python3 -I research/hybrid-fusion/diagnose.py /tmp/fusionbench.json [corpus]

For every question where the cosine leg puts the target first and the shipped
hybrid does not, it prints the keyword leg's ranking and what overtook the
target. Then it summarises by corpus, question set and language.
"""

import json
import sys
from collections import Counter, defaultdict

K = 60


def rrf_parts(q, path):
    lex = next((i + 1 for i, h in enumerate(q["lex"]) if h["path"] == path), 0)
    vec = next((i for i, h in enumerate(q["vec"]) if h["path"] == path), None)
    s_lex = 1 / (lex + K) if lex else 0.0
    s_vec = 1 / (vec + K) if vec is not None else 0.0
    return lex, (vec + 1 if vec is not None else 0), s_lex, s_vec


def short(p):
    return p.replace("compiled/", "")


def main():
    data = json.load(open(sys.argv[1]))
    only = sys.argv[2] if len(sys.argv) > 2 else None
    qs = data["questions"]
    summary = defaultdict(Counter)
    for q in qs:
        for f in ("lex", "vec", "shipped", "terms", "target_terms"):
            q[f] = q[f] or []
        corpus, qset = q["set"].split("/")
        if only and corpus != only:
            continue
        key = (corpus, qset, q["lang"])
        s = summary[key]
        s["n"] += 1
        vec_top = q["vec"][0]["path"] if q["vec"] else None
        lex_top = q["lex"][0]["path"] if q["lex"] else None
        hyb_top = q["shipped"][0] if q["shipped"] else None
        t = q["target"]
        s["vec1"] += vec_top == t
        s["lex1"] += lex_top == t
        s["hyb1"] += hyb_top == t
        s["lex_pages"] += len(q["lex"])
        s["terms"] += len(q["terms"])
        s["target_terms"] += len(q["target_terms"])
        t_lex = next((i + 1 for i, h in enumerate(q["lex"]) if h["path"] == t), 0)
        s["target_in_lex"] += t_lex > 0
        s["lex_empty"] += not q["lex"]
        if vec_top == t and hyb_top != t:
            s["lost"] += 1
            s["lost_target_not_in_lex"] += t_lex == 0
            w = hyb_top
            wl, wv, _, _ = rrf_parts(q, w)
            s["lost_winner_lex_top3"] += 0 < wl <= 3
            if qset == "spike" and corpus == (only or "starter"):
                print(f"\n{corpus} {q['id']} {q['lang']}: {q['text']}")
                print(f"  target {short(t)}: vec 1, keyword {t_lex or '-'} of {len(q['lex'])};"
                      f" target matches {q['target_terms']} of {q['terms']}")
                print(f"  winner {short(w)}: vec {wv}, keyword {wl or '-'}")
                print("  keyword top 5: " + ", ".join(
                    f"{short(h['path'])} {h['score']:.1f}" for h in q["lex"][:5]))
        if hyb_top == t and vec_top != t:
            s["won"] += 1
    print("\ncorpus   set      lang  n  vec1 lex1 hyb1 | lost won | lost:target-not-in-keyword-leg"
          " winner-keyword-top3 | keyword pages/q  terms/q  target-terms/q  target-in-keyword-leg")
    for key in sorted(summary):
        s = summary[key]
        n = s["n"]
        print(f"{key[0]:8} {key[1]:8} {key[2]:4} {n:2} {s['vec1']:4} {s['lex1']:4} {s['hyb1']:4} |"
              f" {s['lost']:4} {s['won']:3} | {s['lost_target_not_in_lex']:2}"
              f" {s['lost_winner_lex_top3']:2} | {s['lex_pages']/n:5.1f} {s['terms']/n:5.1f}"
              f" {s['target_terms']/n:5.1f} {s['target_in_lex']:3}")


if __name__ == "__main__":
    main()
