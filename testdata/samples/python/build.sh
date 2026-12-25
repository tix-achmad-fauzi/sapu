#!/usr/bin/env bash
set -euo pipefail

# Building the wheel straight from the source makes both build/ and dist/.
uv build --wheel
# The two usual names of a virtual environment, made by the two usual tools.
uv venv .venv
python3 -m venv venv
