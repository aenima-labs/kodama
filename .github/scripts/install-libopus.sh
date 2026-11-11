#!/usr/bin/env bash
# Installs libopus-dev (pion/opus CGo) on an Ubuntu 24.04 runner.
#
# apt first. When the runner cannot reach its apt mirror (11 Nov 2026: every
# Go job failed resolving azure.archive.ubuntu.com), fetch the noble .debs
# from other Ubuntu mirrors and install them only if they match the SHA-256
# in Ubuntu's noble Packages index.
set -euo pipefail

if sudo apt-get update -q && sudo apt-get install -y libopus-dev; then
  exit 0
fi
echo "apt could not install libopus-dev; trying pinned .debs from other mirrors" >&2

mirrors=(
  https://mirror.math.princeton.edu/pub/ubuntu
  https://ftp.halifax.rwth-aachen.de/ubuntu
  https://mirrors.kernel.org/ubuntu
)
debs=(
  "libopus0_1.4-1build1_amd64.deb 6d8da32a832e655c9603543b47a0bc90c6f60bdee0c00fe7499bd50acad566cf"
  "libopus-dev_1.4-1build1_amd64.deb 0e45f9bfc068f27d2a41a0aa8c54fb85beadc7ecbe60fd16ae4f2707909f8d66"
)
dir=$(mktemp -d)
files=()
for entry in "${debs[@]}"; do
  read -r name sum <<<"$entry"
  ok=""
  for mirror in "${mirrors[@]}"; do
    if curl -fsSL --retry 2 -o "$dir/$name" "$mirror/pool/main/o/opus/$name" &&
      echo "$sum  $dir/$name" | sha256sum -c --quiet -; then
      ok=1
      break
    fi
  done
  if [[ -z "$ok" ]]; then
    echo "could not fetch a verified $name" >&2
    exit 1
  fi
  files+=("$dir/$name")
done
sudo dpkg -i "${files[@]}"
