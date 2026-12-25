#!/usr/bin/env bash
set -euo pipefail

# CMake has no fixed build folder: "build" is the common one, and
# "cmake-build-<type>" is the one that CLion passes.
for dir in build cmake-build-debug; do
  cmake -S . -B "$dir"
  cmake --build "$dir"
done
