#!/usr/bin/env bash
set -euo pipefail

# Odin has no fixed output folder and doesn't make one; these are the two the
# mapping names.
for dir in build bin; do
  mkdir -p "$dir"
  odin build . -out:"$dir/hello"
done
