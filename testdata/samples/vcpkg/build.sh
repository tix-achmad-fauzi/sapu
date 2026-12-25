#!/usr/bin/env bash
set -euo pipefail

export VCPKG_DISABLE_METRICS=1
# GitHub's runners keep vcpkg in VCPKG_INSTALLATION_ROOT, outside PATH.
"${VCPKG_INSTALLATION_ROOT:+$VCPKG_INSTALLATION_ROOT/}vcpkg" install --overlay-ports=overlay-ports
