#!/usr/bin/env bash
set -euo pipefail

export NG_CLI_ANALYTICS=false
npm install --no-audit --no-fund
npm run build
