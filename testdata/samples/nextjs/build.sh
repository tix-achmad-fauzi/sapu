#!/usr/bin/env bash
set -euo pipefail

export NEXT_TELEMETRY_DISABLED=1
npm install --no-audit --no-fund
npm run build
