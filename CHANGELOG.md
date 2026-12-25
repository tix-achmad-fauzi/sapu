# Changelog

All notable changes to `sapu` are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - Unreleased

The first release.

### Added

- `sapu scan` finds build output and dependency folders below a path, shows their sizes, and saves
  the result.
- `sapu list` shows the last scan again.
- `sapu delete` checks each folder again, asks, and deletes. It has `--dry-run`, `--yes` and `--deps`.
- `sapu mappings` shows the active mappings.
- Built-in mappings for 20 project types.
- Your own mappings in `mappings.yaml`, which can add, replace or turn off a type.
- `--type` to limit a command to some types, and `--json` for machine-readable output.
- `sapu --version`.
- Archives for Linux, macOS and Windows on amd64 and arm64, with `checksums.txt`.
