"""Expand a synthetic L1 profile into raw item responses.

Usage (from the repo root):
    uv run python onboarding/fixtures/expand_profile.py aino "Aina Kaarnisto" donor-aino

Reads onboarding/fixtures/<name>/profile.yaml and writes l1_responses.yaml next
to it, in the format of fixtures/albert/l1_responses.yaml.
"""
import math
import sys
from pathlib import Path

import yaml

name, display, slug = sys.argv[1:4]
root = Path(__file__).resolve().parents[2]
prof = yaml.safe_load(open(f"{root}/onboarding/fixtures/{name}/profile.yaml"))

def items_of(inst):
    if "items" in inst:
        return [(it, inst["scale"]) for it in inst["items"]]
    return [(it, p["scale"]) for p in inst["parts"] for it in p["items"]]

def key_of(inst_id, it):
    for k in ("facet", "value", "foundation", "dimension"):
        if k in it: return it[k]
    return "all"

def spread(target, n, lo, hi):
    """n integer scored values in [lo,hi] whose mean is target."""
    total = round(target * n)
    base = math.floor(total / n)
    extra = total - base * n
    return [min(hi, base + (1 if i < extra else 0)) for i in range(n)]

out = {"donor_id": prof["donor_id"], "responses": {}}
for inst_id in ["hexaco-pi-r", "pvq-rr", "mfq-30", "ecr-r", "nfc-18", "crt-2"]:
    inst = yaml.safe_load(open(f"{root}/onboarding/instruments/{inst_id}.yaml"))
    targets = prof[inst_id]
    resp = {}
    if inst_id == "crt-2":
        crt = {}
        for it in inst["items"]:
            ans = targets[str(it["id"])]
            cls = "correct" if ans == it["correct_answer"] or ans.lower() == str(it["correct_answer"]).lower() else (
                "intuitive" if ans.lower().startswith(it["intuitive_lure"]) else "other")
            crt[str(it["id"])] = {"answer": ans, "classification": cls}
        out["responses"][inst_id] = crt
        continue
    groups = {}
    for it, scale in items_of(inst):
        groups.setdefault(key_of(inst_id, it), []).append((it, scale))
    for key, members in groups.items():
        if key == "CATCH":
            for it, _ in members: resp[str(it["id"])] = targets["CATCH"][str(it["id"])]
            continue
        if key not in targets: sys.exit(f"{inst_id}: no target for {key!r}")
        lo, hi = members[0][1]["min"], members[0][1]["max"]
        vals = spread(targets[key], len(members), lo, hi)
        for (it, _), v in zip(members, vals):
            resp[str(it["id"])] = (lo + hi - v) if it.get("reverse_scored") else v
    missing = set(targets) - set(groups) - {"CATCH"}
    if missing: sys.exit(f"{inst_id}: unknown targets {missing}")
    resp = dict(sorted(resp.items(), key=lambda kv: int(kv[0])))
    if inst_id == "mfq-30":
        part_of = {str(it["id"]): p["id"] for p in inst["parts"] for it in p["items"]}
        resp = {pid: {k: v for k, v in resp.items() if part_of[k] == pid} for pid in ("relevance", "judgment")}
    out["responses"][inst_id] = resp

hdr = f"""# Synthetic L1 raw item responses for the demo presence {display}
# ({slug}), in the format of fixtures/albert/l1_responses.yaml.
#
# Generated from profile.yaml: each dimension's items are set so their scored
# mean equals the profile target; reverse-keyed items carry the mirrored raw
# value. Not an assessment of any real person (docs/16-demo.md).
# Post to a presence with: uv run inv onboarding.answer-fixture --donor={slug}
"""
with open(f"{root}/onboarding/fixtures/{name}/l1_responses.yaml", "w") as f:
    f.write(hdr)
    yaml.safe_dump(out, f, sort_keys=False, allow_unicode=True)
print({k: len(v) for k, v in out["responses"].items()})
