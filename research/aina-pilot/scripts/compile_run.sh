#!/bin/bash
# compile_run.sh NAME KIND MODEL THINK [FILE...]
# Compiles files into the scratch presence under research/aina-pilot/runs/NAME/.
#   KIND   empty | starter   (what new_root.sh lays down when the run is new)
#   THINK  on | off | default
#   FILE   paths; with none, the five starter transcripts and two letters in
#          the order they were told.
# Extra flags for memorome-compile go in COMPILE_FLAGS (e.g. "--timeout 20m").
# Re-running continues: finished files are skipped.
set -uo pipefail
name=$1; kind=$2; model=$3; think=$4; shift 4
here=$(cd "$(dirname "$0")/../../.." && pwd)
pilot=$here/research/aina-pilot
root=$pilot/runs/$name
bin=${MEMOROME_COMPILE:-$pilot/.bin/memorome-compile}
if [ ! -x "$bin" ]; then
  mkdir -p "$(dirname "$bin")"
  (cd "$here/backend" && go build -tags sqlite_fts5 -o "$bin" ./cmd/memorome-compile) || exit 1
fi
[ -d "$root/aina-scratch" ] || "$pilot/scripts/new_root.sh" "$root" "$kind" >/dev/null || exit 1
raw=$root/aina-scratch/raw
if [ $# -eq 0 ]; then
  set -- "$raw/transcripts/session-aina-l3-1.md" "$raw/transcripts/session-aina-l3-2.md" \
         "$raw/media/annual-letter-1993-01.md" "$raw/transcripts/session-aina-l3-3.md" \
         "$raw/media/letter-to-staff-2009-10-14.md" "$raw/transcripts/session-aina-l3-4.md" \
         "$raw/transcripts/session-aina-l3-5.md"
fi
thinkflag=""; [ "$think" != default ] && thinkflag="--think $think"
cd "$here/backend" || exit 1
# --embed local: the pilot's runs were embedded with Ollama; keep them so.
KODAMA__LOG__LEVEL=debug "$bin" --root "$root" --presence aina-scratch --display-name "Aina Kaarnisto" \
  --embed local --model "$model" $thinkflag ${COMPILE_FLAGS:-} --log "$root/runs.jsonl" "$@" >>"$root/compile.log" 2>&1
status=$?
grep -E '^(compiled|failed|skipped) ' "$root/compile.log" | tail -n $#
exit $status
