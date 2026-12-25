#!/usr/bin/env bash
set -euo pipefail

# A dependency fetched from a URL is what fills zig-pkg; a file: URL keeps it local.
tar -czf greet.tar.gz greet
zig fetch --save=greet "file://$PWD/greet.tar.gz"
zig build
