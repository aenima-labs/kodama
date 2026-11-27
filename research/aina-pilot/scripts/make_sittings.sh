#!/bin/bash
# make_sittings.sh MODEL [CARD...]
# For each card: generate a sitting, check it against the card, and generate
# once more if the check fails. Attempts are kept under sittings/attempts/;
# the last attempt of each card is copied to sittings/. One JSON line per
# check goes to sittings/checks.jsonl.
set -uo pipefail
model=$1; shift
pilot=$(cd "$(dirname "$0")/.." && pwd)
repo=$(cd "$pilot/../.." && pwd)
cd "$repo" || exit 1
[ $# -eq 0 ] && set -- "$pilot"/cards/*.yaml
mkdir -p "$pilot/sittings/attempts"
for card in "$@"; do
  name=$(basename "$card" .yaml)
  for attempt in 1 2; do
    out=$pilot/sittings/attempts/$name.try$attempt.md
    [ -f "$out" ] || uv run python "$pilot/scripts/gen_sitting.py" "$card" "$out" --model "$model" ${GEN_FLAGS:-} || exit 1
    rep=$(uv run python "$pilot/scripts/check_sitting.py" "$card" "$out" --json); ok=$?
    echo "$rep" | sed "s/^{/{\"attempt\": $attempt, /" >> "$pilot/sittings/checks.jsonl"
    cp "$out" "$pilot/sittings/$name.md"
    if [ $ok -eq 0 ]; then echo "PASS $name (attempt $attempt)"; break; fi
    echo "FAIL $name (attempt $attempt)"
  done
done
