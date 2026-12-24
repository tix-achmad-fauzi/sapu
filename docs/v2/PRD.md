# PRD, phase 2: Git check, sizes and saved scan

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** second part of delivery step 1, "Read-only core"
- **Date extracted:** 2026-12-24
- **Summary:** each found folder gets a size, an age and a safety verdict; the scan is saved, and `sapu list` shows it again.

## Overview and goals

- **Recover space quickly.** One command shows how much space build output uses under a folder.
- **Never delete work that Git doesn’t ignore.** This phase builds that verdict; v4 acts on it.

## User stories

- As a backend developer with many Maven and Gradle projects, I want to see every output folder with its size, so that I know what is worth deleting.

## Requirements and acceptance criteria

| ID | Requirement | Accepted when | Covered here |
| --- | --- | --- | --- |
| R3 | Show results | Each row has type, size, last change and path, sorted by largest first, with totals; build output and dependencies are separate groups | Completes v1 |
| R4 | List the last scan | `list` shows the saved result and its date; with no saved scan, it says to run `scan` | Fully |
| R7 | Git guarantee | In a Git project, a folder is deleted only if it holds no tracked file and Git ignores everything in it | The verdict. Deletion follows in v4 |
| R8 | Explain skipped folders | Each skipped folder is shown with its reason, such as a missing `.gitignore` entry | Fully |
| R9 | Protect projects outside Git | Types marked “Skipped” outside Git are never deleted there; other types need marker, name and confirmation | The verdict. Confirmation follows in v4 |

The Git guarantee applies to dependency folders too, so a `vendor/` folder committed to Git is always kept. If the Git check can’t run inside a Git project, for example because Git isn’t installed, the folder is skipped.

### Added requirement

| ID | Requirement | Accepted when |
| --- | --- | --- |
| P1 | Protect nested repositories | A matched folder that contains another Git repository is skipped, and the reason names it |

P1 is not in the source PRD. It was decided on 2026-12-24, after a test showed that `git ls-files` prints nothing for an ignored folder holding a repository with its own commits and uncommitted files. It covers bare repositories too, so a build folder where a tool keeps a bare clone as a cache is also skipped.

## Non-functional requirements

- **Speed:** scanning 200 projects takes under 10 seconds on a laptop SSD. This is a starting target to confirm with a benchmark.
- **Exit codes:** `0` success, `1` failure, `2` finished but some folders were skipped or failed.
- **Privacy:** no network calls and no usage tracking.

## Out of scope

- Grouping by project and Gradle modules without a build file (v3)
- Any deletion (v4)
- `--json` and user mappings (v5)
- `--older-than` and `--min-size` (product version 1.1)
