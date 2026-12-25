#!/usr/bin/env bash
set -euo pipefail

export FLUTTER_SUPPRESS_ANALYTICS=true
flutter --suppress-analytics pub get ${SAMPLE_OFFLINE:+--offline}
# A bundle is the smallest thing to build: it needs no platform folders.
flutter --suppress-analytics build bundle --no-pub
