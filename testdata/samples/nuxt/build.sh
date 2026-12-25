#!/usr/bin/env bash
set -euo pipefail

export NUXT_TELEMETRY_DISABLED=1
npm install --no-audit --no-fund
# "nuxt prepare" makes .nuxt; "nuxt build" makes .output.
npx --no-install nuxt prepare
npm run build
