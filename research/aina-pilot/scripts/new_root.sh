#!/bin/bash
# new_root.sh DIR [empty|starter]
# Lays down a scratch presence "aina-scratch" under DIR for memorome-compile.
#   empty   — SCHEMA.md, the raw transcripts and letters, and an empty compiled/
#             (index, log, brief, the onboarding identity page). For the baseline.
#   starter — the whole donor-aina starter, compiled pages included.
set -euo pipefail
dir=$1; kind=${2:-empty}
here=$(cd "$(dirname "$0")/../../.." && pwd)
src=$here/data/memorome-starter/donor-aina
dst=$dir/aina-scratch
[ -e "$dst" ] && { echo "$dst exists" >&2; exit 1; }
mkdir -p "$dst/raw/transcripts" "$dst/raw/media"
cp "$src/SCHEMA.md" "$dst/"
cp "$src"/raw/transcripts/*.md "$dst/raw/transcripts/"
cp "$src"/raw/media/*.md "$dst/raw/media/"
if [ "$kind" = starter ]; then
  cp -R "$src/compiled" "$dst/compiled"
else
  for d in entities events themes voice voids synthesis; do mkdir -p "$dst/compiled/$d"; done
  cp "$src/compiled/voice/identity.md" "$dst/compiled/voice/"
  printf -- '---\ntitle: Index\ntags: [index]\nupdated: 2026-09-08\n---\n\n# Aina Kaarnisto — Memorome Index\n\n*Auto-updated after each session.*\n\n## Synthesis\n\n[Current briefing](synthesis/current.md) - Short session-start briefing, kept current on every ingest\n' > "$dst/compiled/index.md"
  printf -- '# Aina Kaarnisto — Change Log\n\n*Append-only. Format: ## [YYYY-MM-DD] op | path | summary*\n' > "$dst/compiled/log.md"
  printf -- '---\ntitle: Current briefing\ntags: [synthesis, brief]\nstatus: unverified\nsources: []\nupdated: 2026-09-08\n---\n\n# What Kodama currently knows\n\nNo sittings have been compiled yet.\n' > "$dst/compiled/synthesis/current.md"
fi
echo "$dst"
