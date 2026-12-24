# PRD, phase 1: mappings and basic scan

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** first part of delivery step 1, "Read-only core"
- **Date extracted:** 2026-12-24
- **Summary:** `sapu scan` finds build output and dependency folders by marker file and name, and prints them. Nothing can be deleted.

## Overview and goals

Load the built-in mappings, walk a folder tree and list every matching folder at any depth. This phase proves the matching on real projects before sizes, Git checks or deletion exist.

## User stories

- As a developer who switches between stacks, I want one command to clean all of them, so that I don’t run each tool’s own clean command. *(This phase: one command finds all of them.)*
- As a developer on a multi-module project, I want one scan from the root to find the output of every nested module, so that I don’t have to clean each one.

## Requirements and acceptance criteria

| ID | Requirement | Accepted when | Covered here |
| --- | --- | --- | --- |
| R1 | Scan a folder tree | Every folder matching a mapping is found at any depth, including nested modules and modules of a different stack | Fully, except Gradle modules without a build file (R18, v3) |
| R2 | Match on marker and name | A `build/` or `target/` folder without its marker file is never listed | Fully |
| R3 | Show results | Each row has type, size, last change and path, sorted by largest first, with totals; build output and dependencies are separate groups | Type, path and separate groups. Size, last change, sorting and totals follow in v2 |
| R12 | Stay inside the scanned path | Symbolic links are never followed during scan or delete | Scan. Delete follows in v4 |
| R13 | Survive errors | A locked or forbidden folder is reported, and the rest still get processed | Scan. Delete follows in v4 |

The built-in mapping table in [docs/PRD.md](../PRD.md#built-in-mappings) is part of this phase. All 20 entries must be present.

## Non-functional requirements

- **Platforms:** Linux, macOS and Windows, on both amd64 and arm64.
- **Privacy:** no network calls and no usage tracking.
- **Exit codes:** `0` success, `1` failure, `2` finished but some folders were skipped or failed.
- **License file** in the repository from the first commit. The repository has no commits yet, so it belongs here rather than in v6.

## Out of scope

| Item | Phase |
| --- | --- |
| Git check, sizes, skipped folders, saved scan, `list` (R4, R7, R8, R9) | v2 |
| Grouping by project, Gradle modules without a build file (R17, R18) | v3 |
| `delete` (R5, R6, R10, R11) | v4 |
| `mappings.yaml`, `mappings`, `--json`, `--yes`, `--deps` (R14, R15, R16) | v5 |
| README, CI, releases | v6 |
