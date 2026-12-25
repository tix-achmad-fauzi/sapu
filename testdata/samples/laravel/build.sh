#!/usr/bin/env bash
set -euo pipefail

composer install --no-interaction --no-progress
npm install --no-audit --no-fund
npm run build
