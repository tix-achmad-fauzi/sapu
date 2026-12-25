#!/usr/bin/env bash
set -euo pipefail

go mod vendor
# The go command has no fixed output folder; these are the two the mapping names.
go build -o bin/hello .
go build -o dist/hello .
