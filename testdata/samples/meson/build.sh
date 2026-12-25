#!/usr/bin/env bash
set -euo pipefail

# Meson has no fixed build folder; these are the two the mapping names.
for dir in build builddir; do
  meson setup "$dir"
  meson compile -C "$dir"
done
