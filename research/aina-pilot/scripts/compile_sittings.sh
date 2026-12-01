#!/bin/bash
# compile_sittings.sh NAME MODEL THINK
# SITTINGS_DIR picks another folder of sittings (default: sittings/).
# Compiles the ten sittings on top of the starter, one at a time. A file whose
# pass fails gets one more pass. compiled/ is copied to snapshots/NN after each
# file, so every change can be traced to a sitting.
set -uo pipefail
name=$1; model=$2; think=$3
pilot=$(cd "$(dirname "$0")/.." && pwd)
run=$pilot/runs/$name
sittings=${SITTINGS_DIR:-$pilot/sittings}
for f in "$sittings"/[0-9][0-9]-*.md; do
  nn=$(basename "$f" | cut -c1-2)
  [ -d "$run/aina-scratch" ] || "$pilot/scripts/new_root.sh" "$run" starter >/dev/null || exit 1
  [ -d "$run/snapshots/00" ] || { mkdir -p "$run/snapshots"; cp -R "$run/aina-scratch/compiled" "$run/snapshots/00"; }
  for try in 1 2; do
    "$pilot/scripts/compile_run.sh" "$name" starter "$model" "$think" "$f" && break
    echo "pass $try failed: $(basename "$f")"
  done
  rm -rf "$run/snapshots/$nn"; cp -R "$run/aina-scratch/compiled" "$run/snapshots/$nn"
done
