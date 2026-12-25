#!/usr/bin/env bash
set -euo pipefail

gradle --no-daemon ${SAMPLE_OFFLINE:+--offline} build
