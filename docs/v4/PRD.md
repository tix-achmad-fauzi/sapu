# PRD, phase 4: safe deletion

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** delivery step 2, "Safe deletion"
- **Date extracted:** 2026-12-24
- **Summary:** `sapu delete` removes eligible folders after confirmation, asks separately about dependencies, and checks everything again first.

## Overview and goals

- **Recover space quickly.** A second command frees the space that `scan` found.
- **Never delete work that Git doesn’t ignore.** In a Git project, a folder is deleted only when Git ignores everything inside it.

This is the first phase that can remove files.

## User stories

- As a cautious user, I want to preview and confirm a deletion, so that I don’t lose anything by mistake.
- As a web or PHP developer, I want to be asked separately about `node_modules` and `vendor`, so that I choose when to download them again.

## Requirements and acceptance criteria

| ID | Requirement | Accepted when | Covered here |
| --- | --- | --- | --- |
| R5 | Delete all build output | After one confirmation showing count and size, every eligible folder is deleted; only `y` or `yes` continues | Fully |
| R6 | Ask about dependencies | If any are found, a second question appears with “no” as the default; with none found, it doesn’t appear | Fully |
| R7 | Git guarantee | In a Git project, a folder is deleted only if it holds no tracked file and Git ignores everything in it | Completes v2 |
| R9 | Protect projects outside Git | Types marked “Skipped” outside Git are never deleted there; other types need marker, name and confirmation | Completes v2 |
| R10 | Preview | `--dry-run` prints the same list as a real run and removes nothing | Fully |
| R11 | Check again at deletion | The mapping and Git checks run again just before each folder is deleted | Fully |
| R12 | Stay inside the scanned path | Symbolic links are never followed during scan or delete | Completes v1 |
| R13 | Survive errors | A locked or forbidden folder is reported, and the rest still get processed | Completes v1 |
| R16 | Work in scripts | Without a terminal, `delete` refuses to run unless `--yes` is given, and keeps dependencies unless `--deps` is also given | Refusal only. `--yes` and `--deps` follow in v5 |

P1 from [v2](../v2/PRD.md#added-requirement) applies to deletion as well.

## Non-functional requirements

- **Exit codes:** `0` success, `1` failure, `2` finished but some folders were skipped or failed.
- **Platforms:** Linux, macOS and Windows, on both amd64 and arm64.
- **Privacy:** no network calls and no usage tracking.

## Out of scope

- `--yes`, `--deps` and `--json` (v5)
- `--trash`, `--exclude` and picking individual folders (product version 1.1)
- Loose files and global caches (not in version 1)
